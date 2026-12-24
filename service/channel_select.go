package service

import (
	"errors"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

// RetryParam is request-scoped relay retry state and must not be shared across goroutines.
type RetryParam struct {
	Ctx                *gin.Context
	TokenGroup         string
	ModelName          string
	Retry              *int
	ExcludedChannelIDs []int
	resetNextTry       bool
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
	if p.resetNextTry {
		p.resetNextTry = false
		return
	}
	if p.Retry == nil {
		p.Retry = new(int)
	}
	*p.Retry++
}

func (p *RetryParam) ResetRetryNextTry() {
	p.resetNextTry = true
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
	if v, ok := p.Ctx.Get(ginKeyFixedGroupRoute); ok {
		r := v.(*groupCombinationRuntime)
		if r.AdmittedChannelID == 0 && r.SelectedChannel == failed {
			r.SelectedChannel = next
		}
	}
	return next
}

func (p *RetryParam) nextChannelWithRetryExclusions(group string, retry int) (*model.Channel, error) {
	if err := ratio_setting.CheckGroupOpenAt(group, time.Now()); err != nil {
		return nil, err
	}
	if id := preferredCodexChannel(p.Ctx, group, p.ModelName); id > 0 && !slices.Contains(p.ExcludedChannelIDs, id) {
		return getGroupMemberChannel(p.Ctx, group, p.ModelName, id, p.ExcludedChannelIDs)
	}
	for {
		channel, err := getRandomChannelForRequest(p.Ctx, group, p.ModelName, retry, p.ExcludedChannelIDs)
		if channel != nil || err != nil || len(p.ExcludedChannelIDs) == 0 {
			return channel, err
		}
		p.ExcludedChannelIDs = p.ExcludedChannelIDs[1:]
	}
}

// CacheGetRandomSatisfiedChannel tries to get a random channel that satisfies the requirements.
// 尝试获取一个满足要求的随机渠道。
//
// For "auto" tokenGroup with cross-group Retry enabled:
// 对于启用了跨分组重试的 "auto" tokenGroup：
//
//   - Each group will exhaust all its priorities before moving to the next group.
//     每个分组会用完所有优先级后才会切换到下一个分组。
//
//   - Uses ContextKeyAutoGroupIndex to track current group index.
//     使用 ContextKeyAutoGroupIndex 跟踪当前分组索引。
//
//   - Uses ContextKeyAutoGroupRetryIndex to track the global Retry count when current group started.
//     使用 ContextKeyAutoGroupRetryIndex 跟踪当前分组开始时的全局重试次数。
//
//   - priorityRetry = Retry - startRetryIndex, represents the priority level within current group.
//     priorityRetry = Retry - startRetryIndex，表示当前分组内的优先级级别。
//
//   - When GetRandomSatisfiedChannel returns nil (priorities exhausted), moves to next group.
//     当 GetRandomSatisfiedChannel 返回 nil（优先级用完）时，切换到下一个分组。
//
// Example flow (2 groups, each with 2 priorities, RetryTimes=3):
// 示例流程（2个分组，每个有2个优先级，RetryTimes=3）：
//
//	Retry=0: GroupA, priority0 (startRetryIndex=0, priorityRetry=0)
//	         分组A, 优先级0
//
//	Retry=1: GroupA, priority1 (startRetryIndex=0, priorityRetry=1)
//	         分组A, 优先级1
//
//	Retry=2: GroupA exhausted → GroupB, priority0 (startRetryIndex=2, priorityRetry=0)
//	         分组A用完 → 分组B, 优先级0
//
//	Retry=3: GroupB, priority1 (startRetryIndex=2, priorityRetry=1)
//	         分组B, 优先级1
func CacheGetRandomSatisfiedChannel(param *RetryParam) (selected *model.Channel, selectedGroup string, selectionErr error) {
	if lockedRelaySession(param.Ctx) != nil && (param.GetRetry() > 0 || len(param.ExcludedChannelIDs) > 0) {
		return nil, param.TokenGroup, errSessionChannelUnavailable
	}
	if err := ratio_setting.CheckGroupOpenAt(param.TokenGroup, time.Now()); err != nil {
		return nil, param.TokenGroup, err
	}
	defer func() {
		if selected != nil {
			if err := ratio_setting.CheckGroupOpenAt(selectedGroup, time.Now()); err != nil {
				selected = nil
				selectionErr = err
			}
		}
	}()
	var channel *model.Channel
	var err error
	selectGroup := param.TokenGroup
	userGroup := common.GetContextKeyString(param.Ctx, constant.ContextKeyUserGroup)

	if modelCombinationChannel, modelCombinationGroup, enabled, modelCombinationErr := ResolveModelGroupCombinationChannel(param.Ctx, param.ModelName, param.ExcludedChannelIDs); enabled {
		return modelCombinationChannel, modelCombinationGroup, modelCombinationErr
	} else if ratio_setting.IsGroupCombination(param.TokenGroup) {
		common.SetContextKey(param.Ctx, constant.ContextKeyGroupCombination, param.TokenGroup)
		channel, selectGroup, _, err = resolveGroupCombinationChannelWithContext(param.Ctx, param.TokenGroup, param.ModelName, param.ExcludedChannelIDs)
		if channel != nil {
			common.SetContextKey(param.Ctx, constant.ContextKeyUsingGroup, selectGroup)
		}
		return channel, selectGroup, err
	} else if s := lockedRelaySession(param.Ctx); s != nil && (param.TokenGroup == "auto" || IsRuleAutoGroup(param.TokenGroup)) {
		groups := GetUserAutoGroup(userGroup)
		if IsRuleAutoGroup(param.TokenGroup) {
			groups = GetRuleAutoGroupCandidates(userGroup, param.TokenGroup)
		}
		index := slices.Index(groups, s.LastGroup)
		if index < 0 {
			return nil, s.LastGroup, errSessionChannelUnavailable
		}
		SetAutoGroupAffinityIndex(param.Ctx, s.LastGroup, index)
		channel, err = getGroupMemberChannel(param.Ctx, s.LastGroup, param.ModelName, s.LastChannelID, nil)
		return channel, s.LastGroup, err
	} else if IsRuleAutoGroup(param.TokenGroup) {
		runtime, ok := GetRuleAutoGroupRuntime(param.Ctx)
		if !ok || runtime.SelectedGroup == "" || runtime.CurrentIndex >= len(runtime.Candidates) {
			return nil, selectGroup, errors.New("rule auto group has no available candidate")
		}
		selectGroup = runtime.SelectedGroup
		channel, err = param.nextChannelWithRetryExclusions(selectGroup, param.GetRetry())
		if err != nil {
			return nil, selectGroup, err
		}
		if channel != nil {
			common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroup, selectGroup)
			common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, runtime.CurrentIndex)
		}
	} else if param.TokenGroup == "auto" {
		if len(setting.GetAutoGroups()) == 0 {
			return nil, selectGroup, errors.New("auto groups is not enabled")
		}
		autoGroups := GetUserAutoGroup(userGroup)

		// startGroupIndex: the group index to start searching from
		// startGroupIndex: 开始搜索的分组索引
		startGroupIndex := 0
		crossGroupRetry := common.GetContextKeyBool(param.Ctx, constant.ContextKeyTokenCrossGroupRetry)

		if lastGroupIndex, exists := common.GetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex); exists {
			if idx, ok := lastGroupIndex.(int); ok {
				startGroupIndex = idx
			}
		}

		if previous := common.GetContextKeyString(param.Ctx, constant.ContextKeyAutoGroup); previous != "" && startGroupIndex < len(autoGroups) && autoGroups[startGroupIndex] != previous {
			model.TraceGroup(param.Ctx, "retry", previous)
		}
		for i := startGroupIndex; i < len(autoGroups); i++ {
			autoGroup := autoGroups[i]
			// Calculate priorityRetry for current group
			// 计算当前分组的 priorityRetry
			priorityRetry := param.GetRetry()
			// If moved to a new group, reset priorityRetry and update startRetryIndex
			// 如果切换到新分组，重置 priorityRetry 并更新 startRetryIndex
			if i > startGroupIndex {
				priorityRetry = 0
			}
			logger.LogDebug(param.Ctx, "Auto selecting group: %s, priorityRetry: %d", autoGroup, priorityRetry)

			channel, err = param.nextChannelWithRetryExclusions(autoGroup, priorityRetry)
			if err != nil {
				return nil, autoGroup, err
			}
			if channel == nil {
				model.TraceGroup(param.Ctx, "unavailable", autoGroup)
				// Current group has no available channel for this model, try next group
				// 当前分组没有该模型的可用渠道，尝试下一个分组
				logger.LogDebug(param.Ctx, "No available channel in group %s for model %s at priorityRetry %d, trying next group", autoGroup, param.ModelName, priorityRetry)
				// 重置状态以尝试下一个分组
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupRetryIndex, 0)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				continue
			}
			common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroup, autoGroup)
			step := model.GroupRouteStep{Reason: "auto_order", Group: autoGroup, Rank: i + 1}
			if setting.GetAutoGroupOrderType() == setting.AutoGroupOrderTypeRatioAsc {
				step.Reason = "auto_ratio"
				step.Ratio = common.GetPointer(GetUserGroupRatio(userGroup, autoGroup))
			}
			step.Record(param.Ctx)
			selectGroup = autoGroup
			logger.LogDebug(param.Ctx, "Auto selected group: %s", autoGroup)

			// Prepare state for next retry
			// 为下一次重试准备状态
			if crossGroupRetry && priorityRetry >= common.RetryTimes {
				// Current group has exhausted all retries, prepare to switch to next group
				// This request still uses current group, but next retry will use next group
				// 当前分组已用完所有重试次数，准备切换到下一个分组
				// 本次请求仍使用当前分组，但下次重试将使用下一个分组
				logger.LogDebug(param.Ctx, "Current group %s retries exhausted (priorityRetry=%d >= RetryTimes=%d), preparing switch to next group for next retry", autoGroup, priorityRetry, common.RetryTimes)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				param.ResetRetryNextTry()
			} else {
				// Stay in current group, save current state
				// 保持在当前分组，保存当前状态
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i)
			}
			break
		}
	} else {
		// Retry counters may reset. Never replace the initial admission or
		// restore a session preference once a channel has been bound.
		if lockedRelaySession(param.Ctx) != nil || param.GetRetry() == 0 && len(param.ExcludedChannelIDs) == 0 &&
			common.GetContextKeyInt(param.Ctx, constant.ContextKeyChannelId) == 0 {
			channel, err = selectInitialFixedGroupChannel(param.Ctx, param.TokenGroup, param.ModelName)
		} else {
			channel, err = param.nextChannelWithRetryExclusions(param.TokenGroup, param.GetRetry())
		}
		if err != nil {
			return nil, param.TokenGroup, err
		}
	}
	return channel, selectGroup, nil
}
