package service

import (
	"errors"
	"slices"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/routing"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// RetryParam is request-scoped relay retry state and must not be shared across goroutines.
type RetryParam struct {
	Ctx                *gin.Context
	TokenGroup         string
	ModelName          string
	Retry              *int
	ExcludedChannelIDs []int
	Budget             routing.Budget
	lastFailure        *types.NewAPIError
}

func (p *RetryParam) GetRetry() int {
	if p.Retry == nil {
		return 0
	}
	return *p.Retry
}

func (p *RetryParam) SetRetry(retry int) {
	p.Retry = &retry
}

func (p *RetryParam) IncreaseRetry() {
	if p.Retry == nil {
		p.Retry = new(int)
	}
	*p.Retry++
}

func (p *RetryParam) ExcludeChannel(channelID int) {
	if channelID <= 0 {
		return
	}
	for _, id := range p.ExcludedChannelIDs {
		if id == channelID {
			return
		}
	}
	p.ExcludedChannelIDs = append(p.ExcludedChannelIDs, channelID)
}

// FailoverOpenAIAccount replaces a failed initial selection before admission.
// Combination selection updates its own runtime. Fixed groups normally keep
// their first draw on retry, so explicitly move the pending draw here.
func (p *RetryParam) FailoverOpenAIAccount(failed *model.Channel) *model.Channel {
	ExcludeOpenAIAccount(p.Ctx, failed.OpenAIAccountID)
	p.ExcludeChannel(failed.Id)
	next, _, err := CacheGetRandomSatisfiedChannel(p)
	if err != nil || next == nil || OpenAIAccountExcluded(p.Ctx, next.OpenAIAccountID) {
		return nil
	}
	if r := overflowRuntime(p.Ctx); r != nil && r.Source == "" {
		if r.AdmittedChannelID == 0 && r.SelectedChannel == failed {
			r.SelectedChannel = next
		}
	}
	return next
}

func (p *RetryParam) nextChannelWithRetryExclusions(group string) (*model.Channel, error) {
	if err := ratio_setting.CheckGroupOpenAt(group, routing.Now(p.Ctx)); err != nil {
		return nil, err
	}
	if id := preferredCodexChannel(p.Ctx, group, p.ModelName); id > 0 && !slices.Contains(p.ExcludedChannelIDs, id) {
		return getGroupMemberChannel(p.Ctx, group, p.ModelName, id, p.ExcludedChannelIDs)
	}
	for {
		// Failed channels have already been removed. Always take the best remaining priority.
		channel, err := getRandomChannelForRequest(p.Ctx, group, p.ModelName, 0, p.ExcludedChannelIDs)
		if channel != nil || err != nil || len(p.ExcludedChannelIDs) == 0 {
			return channel, err
		}
		p.ExcludedChannelIDs = p.ExcludedChannelIDs[1:]
	}
}

// PlanInitialRoute is shared by the distributor, group limits and the
// administrator's preview. It never reserves a slot or rotates a credential.
func PlanInitialRoute(c *gin.Context, modelName string, sessionOverride bool) (*model.Channel, string, error) {
	selector := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	if routing.From(c) == nil {
		routing.Begin(c, common.GetContextKeyString(c, constant.ContextKeyUserGroup), selector, modelName)
	}
	var channel *model.Channel
	var err error
	if !sessionOverride && common.GetContextKeyBool(c, constant.ContextKeyTokenSessionGroupFailoverEnabled) {
		channel, selector, err = selectFailoverRoute(c, modelName)
	} else {
		if c.Request != nil {
			EnsureChannelAffinitySessionKey(c, modelName, selector)
		}
		if !sessionOverride && common.GetContextKeyBool(c, constant.ContextKeyTokenModelGroupCombinationEnabled) {
			if _, err = PrepareModelGroupCombination(c, modelName); err != nil {
				return nil, selector, err
			}
		} else if IsRuleAutoGroup(selector) {
			ApplyRuleAutoGroup(c, modelName)
		}
		channel, _, err = CacheGetRandomSatisfiedChannel(&RetryParam{Ctx: c, TokenGroup: selector, ModelName: modelName})
	}
	if channel != nil && err == nil {
		if ratio_setting.IsLegacyGroupCombination(selector) {
			common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, strconv.Itoa(channel.Id))
		}
		CaptureRoute(c, selector, channel)
	}
	var closed *ratio_setting.GroupNotOpenError
	if channel == nil && (err == nil || errors.Is(err, errNoEligibleMember) || errors.Is(err, errNoFailoverChannel) || errors.As(err, &closed)) {
		if quota := quotaSelectionError(c); quota != nil {
			err = quota
		}
	}
	return channel, selector, err
}

// CaptureRoute publishes the choice to admission, logging and pricing. Keep
// Gin's legacy provider fields as an adapter for existing channel implementations.
func CaptureRoute(c *gin.Context, selector string, ch *model.Channel) {
	r := routing.From(c)
	if r == nil || ch == nil {
		return
	}
	d := &r.Decision
	d.RequestModel = r.Model
	d.UpstreamModel = ""
	if selector != "" {
		d.Selector = selector
	}
	d.ActualGroup = common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
	if d.ActualGroup == "" {
		d.ActualGroup = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	}
	d.Combination = common.GetContextKeyString(c, constant.ContextKeyGroupCombination)
	if plan, ok := getSessionGroupFailoverContext(c); ok {
		d.FailoverLevel = common.GetPointer(plan.CurrentLevel)
	}
	d.SessionLocked = lockedRelaySession(c) != nil
	d.ChannelID, d.AccountID = ch.Id, ch.OpenAIAccountID
	d.KeyIndex = nil
	if ch.ChannelInfo.IsMultiKey && common.GetContextKeyInt(c, constant.ContextKeyChannelId) == ch.Id {
		d.KeyIndex = common.GetPointer(common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex))
	}
}

// Only ordinary fixed-group retries can recycle an exhausted channel pool.
// Combinations and automatic plans exhaust their remaining choices first.
func CacheGetRandomSatisfiedChannel(p *RetryParam) (*model.Channel, string, error) {
	c, group := p.Ctx, p.TokenGroup
	if lockedRelaySession(c) != nil && (p.GetRetry() > 0 || len(p.ExcludedChannelIDs) > 0) {
		return nil, group, errSessionChannelUnavailable
	}
	// The first configured model-combination member is only a placeholder.
	if ch, g, enabled, err := ResolveModelGroupCombinationChannel(c, p.ModelName, p.ExcludedChannelIDs); enabled {
		return ch, g, err
	}
	if err := ratio_setting.CheckGroupOpenAt(group, routing.Now(c)); err != nil {
		return nil, group, err
	}
	if ratio_setting.IsGroupCombination(group) {
		common.SetContextKey(c, constant.ContextKeyGroupCombination, group)
		ch, g, _, err := resolveGroupCombinationChannelWithContext(c, group, p.ModelName, p.ExcludedChannelIDs)
		if ch != nil {
			common.SetContextKey(c, constant.ContextKeyUsingGroup, g)
		}
		return ch, g, err
	}
	if group == "auto" || IsRuleAutoGroup(group) {
		return p.selectAutomatic()
	}
	var ch *model.Channel
	var err error
	if lockedRelaySession(c) != nil || p.GetRetry() == 0 && len(p.ExcludedChannelIDs) == 0 && common.GetContextKeyInt(c, constant.ContextKeyChannelId) == 0 {
		ch, err = selectInitialFixedGroupChannel(c, group, p.ModelName)
	} else {
		ch, err = p.nextChannelWithRetryExclusions(group)
	}
	return ch, group, err
}

// chooseMember is the common schedule, hard lock, affinity, access and channel
// selection path for auto, rule, configured and token combinations.
func chooseMember(c *gin.Context, groups []string, start int, modelName string, preferred int, excluded []int) (*model.Channel, routing.Candidate, error) {
	lock := ""
	if s := lockedRelaySession(c); s != nil {
		lock = s.LastGroup
		preferred = s.LastChannelID
	}
	var closed error
	ch, candidate, err := routing.First(groups, start, lock, func(item routing.Candidate) (*model.Channel, error) {
		if err := ratio_setting.CheckGroupOpenAt(item.Group, routing.Now(c)); err != nil {
			if lock != "" {
				return nil, err
			}
			model.TraceGroup(c, "closed", item.Group)
			closed = err
			return nil, nil
		}
		channel, e := getGroupMemberChannel(c, item.Group, modelName, preferred, excluded)
		if e == nil && channel == nil {
			model.TraceGroup(c, "unavailable", item.Group)
		}
		return channel, e
	})
	if err == nil && ch == nil {
		if lock != "" {
			err = errSessionChannelUnavailable
		} else {
			err = closed
		}
	}
	return ch, candidate, err
}

func (p *RetryParam) selectAutomatic() (*model.Channel, string, error) {
	c := p.Ctx
	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	rule := IsRuleAutoGroup(p.TokenGroup)
	ctx := routing.From(c)
	var groups []string
	var runtime *RuleAutoGroupRuntimeContext
	start := common.GetContextKeyInt(c, constant.ContextKeyAutoGroupIndex)
	if rule {
		if lockedRelaySession(c) != nil {
			groups = GetRuleAutoGroupCandidates(userGroup, p.TokenGroup)
		} else {
			var ok bool
			runtime, ok = GetRuleAutoGroupRuntime(c)
			if !ok {
				return nil, p.TokenGroup, errors.New("rule auto group has no available candidate")
			}
			groups, start = runtime.Candidates, runtime.CurrentIndex
		}
	} else if ctx != nil && ctx.AutoGroups != nil {
		groups = ctx.AutoGroups
	} else {
		groups = GetUserAutoGroup(userGroup)
		if ctx != nil {
			ctx.AutoGroups = groups
		}
	}
	if len(groups) == 0 {
		return nil, p.TokenGroup, errors.New("auto group has no available candidate")
	}
	preferred := 0
	if lockedRelaySession(c) == nil && len(p.ExcludedChannelIDs) == 0 {
		preferred, _ = cachedAffinityChannelID(c)
		if preferred > 0 && !rule {
			for i, g := range groups {
				if ratio_setting.CheckGroupOpenAt(g, routing.Now(c)) != nil || !model.IsChannelEnabledForConcreteGroupModel(g, p.ModelName, preferred) {
					continue
				}
				if ch, err := model.CacheGetChannel(preferred); err == nil && ch != nil && ch.Status == common.ChannelStatusEnabled && !IsChannelBlockedForRequest(c, ch) {
					SetAutoGroupAffinityIndex(c, g, i)
					model.TraceGroup(c, "auto_session", g)
					MarkChannelAffinityUsed(c, g, ch.Id)
					return ch, g, nil
				}
			}
		}
	}
	cross := common.GetContextKeyBool(c, constant.ContextKeyTokenCrossGroupRetry)
	retry := len(p.ExcludedChannelIDs) > 0
	if retry && (rule || !cross) && start < len(groups) {
		groups = groups[:start+1]
	}
	ch, item, err := chooseMember(c, groups, start, p.ModelName, preferred, p.ExcludedChannelIDs)
	if err != nil {
		return nil, p.TokenGroup, err
	}
	if ch == nil && retry && start < len(groups) && (rule || !cross) {
		ch, err = p.nextChannelWithRetryExclusions(groups[start])
		item = routing.Candidate{Group: groups[start], Index: start}
	}
	if ch == nil || err != nil {
		return nil, p.TokenGroup, err
	}
	if previous := common.GetContextKeyString(c, constant.ContextKeyAutoGroup); previous != "" && previous != item.Group {
		model.TraceGroup(c, "retry", previous)
	}
	SetAutoGroupAffinityIndex(c, item.Group, item.Index)
	if lockedRelaySession(c) == nil {
		step := model.GroupRouteStep{Reason: "auto_order", Group: item.Group, Rank: item.Index + 1}
		if runtime != nil {
			runtime.CurrentIndex, runtime.SelectedGroup = item.Index, item.Group
			step.Reason = "rule_ratio"
			if runtime.Mode == RuleAutoGroupModeBalanced {
				step.Reason = "rule_balanced"
			}
		} else if setting.GetAutoGroupOrderType() == setting.AutoGroupOrderTypeRatioAsc {
			step.Reason = "auto_ratio"
		}
		if step.Reason != "auto_order" {
			step.Ratio = common.GetPointer(GetUserGroupRatio(userGroup, item.Group))
		}
		step.Record(c)
	}
	return ch, item.Group, nil
}
