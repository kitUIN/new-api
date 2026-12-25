package service

import (
	"errors"
	"github.com/QuantumNous/new-api/pkg/routing"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Clients without a session key may still send explicit continuation state.
func hasConversationHistory(request dto.Request) bool {
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		for _, msg := range r.Messages {
			if msg.Role == "assistant" || msg.Role == "tool" || msg.Role == "function" {
				return true
			}
		}
	case *dto.ClaudeRequest:
		for _, msg := range r.Messages {
			if msg.Role == "assistant" {
				return true
			}
			if !msg.IsStringContent() {
				parts, _ := msg.ParseContent()
				for _, part := range parts {
					if part.Type == "tool_result" {
						return true
					}
				}
			}
		}
	case *dto.GeminiChatRequest:
		for _, msg := range r.Contents {
			if msg.Role == "model" {
				return true
			}
			for _, part := range msg.Parts {
				if part.FunctionResponse != nil {
					return true
				}
			}
		}
	case *dto.OpenAIResponsesCompactionRequest:
		return true
	case *dto.OpenAIResponsesRequest:
		if r.PreviousResponseID != "" || gjson.ParseBytes(r.Conversation).Exists() {
			return true
		}
		history := false
		input := gjson.ParseBytes(r.Input)
		if input.IsArray() {
			input.ForEach(func(_, item gjson.Result) bool {
				kind := item.Get("type").String()
				history = item.Get("role").String() == "assistant" || kind == "item_reference" ||
					kind == "compaction" || strings.HasSuffix(kind, "_call") || strings.HasSuffix(kind, "_output")
				return !history
			})
		}
		return history
	}
	return false
}

// A fixed group has a single member for admission, but must not participate in
// combination retries, breaker updates or the combination session cache.
const ginKeyFixedGroupRoute = "fixed_group_route"

func selectInitialFixedGroupChannel(c *gin.Context, group, modelName string) (*model.Channel, error) {
	preferredID, resumed := cachedAffinityChannelID(c)
	ch, err := getGroupMemberChannel(c, group, modelName, preferredID, nil)
	if err == nil && ch != nil {
		c.Set(ginKeyFixedGroupRoute, &groupCombinationRuntime{
			ModelName:       modelName,
			Members:         []ratio_setting.GroupCombinationMember{{Group: group}},
			SelectedChannel: ch,
			Resumed:         resumed,
		})
	}
	return ch, err
}

type combinationRoute struct {
	index   int
	channel *model.Channel
	depth   int
}

// Only channel saturation is a routing signal. Never consume upstream retry
// budget or trip the breaker, and never bypass the user or group guardrails.
func (r *groupCombinationRuntime) reserve(c *gin.Context, info *relaycommon.RelayInfo) (combinationRoute, *types.NewAPIError) {
	atCapacity := setting.GroupOverflowAtCapacityEnabled.Load()
	var queues []combinationRoute
	var full *types.NewAPIError
	var excluded []int
	for i := r.SelectedIndex; i < len(r.Members); i++ {
		group := r.Members[i].Group
		if ratio_setting.CheckGroupOpenAt(group, routing.Now(c)) != nil {
			continue
		}
		for {
			ch := r.SelectedChannel
			if len(excluded) != 0 || i != r.SelectedIndex {
				var err error
				ch, _, err = selectChannelForRequest(c, group, r.ModelName, 0, excluded)
				if err != nil {
					return combinationRoute{}, routeSelectionError(err)
				}
				if ch == nil {
					break
				}
			}
			excluded = append(excluded, ch.Id)
			slot, err := model.ReserveRelayRoute(c, info, group, ch.Id, ch.ConcurrencyLimit, atCapacity, ch.OpenAIAccountID)
			route := combinationRoute{index: i, channel: ch, depth: slot.QueueDepth}
			if slot.Accepted {
				return route, nil
			}
			if slot.QueueDepth < 0 {
				full = err
			} else if err != nil {
				return combinationRoute{}, err
			} else {
				queues = append(queues, route)
			}
		}
	}
	// One queue pass, preserving group and channel selection order on ties.
	slices.SortStableFunc(queues, func(a, b combinationRoute) int { return a.depth - b.depth })
	for _, route := range queues {
		ch := route.channel
		slot, err := model.ReserveRelayRoute(c, info, r.Members[route.index].Group, ch.Id, ch.ConcurrencyLimit, false, ch.OpenAIAccountID)
		if slot.Accepted {
			return route, nil
		}
		if slot.QueueDepth >= 0 {
			return combinationRoute{}, err
		}
		full = err
	}
	if full == nil {
		full = routeSelectionError(errors.New("no eligible group channel"))
	}
	return combinationRoute{}, full
}

func routeSelectionError(err error) *types.NewAPIError {
	return types.NewErrorWithStatusCode(err, types.ErrorCodeGetChannelFailed, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
}

func overflowRuntime(c *gin.Context) *groupCombinationRuntime {
	v, _ := c.Get(ginKeyGroupCombinationRuntime)
	r, _ := v.(*groupCombinationRuntime)
	if r == nil {
		v, _ = c.Get(ginKeyFixedGroupRoute)
		r, _ = v.(*groupCombinationRuntime)
	}
	return r
}

func PendingGroupRoute(c *gin.Context) bool {
	r := overflowRuntime(c)
	return r != nil && r.SelectedChannel != nil && r.AdmittedChannelID == 0
}

// Resolve before pricing, and only on the initial request, never on retries
// or further WebSocket turns. Return a channel only if context needs rebinding.
func ReserveGroupRoute(c *gin.Context, info *relaycommon.RelayInfo) (*model.Channel, *types.NewAPIError) {
	if !PendingGroupRoute(c) || info.IsCountTokens || info.ResponsesWebSocketWarmup || info.ChannelMeta != nil ||
		common.GetContextKeyString(c, constant.ContextKeyTokenSpecificChannelId) != "" ||
		(info.TaskRelayInfo != nil && info.LockedChannel != nil) {
		return nil, nil
	}
	r := overflowRuntime(c)
	if r.SelectedChannel.Id != common.GetContextKeyInt(c, constant.ContextKeyChannelId) ||
		info.UsingGroup != r.Members[r.SelectedIndex].Group {
		return nil, nil
	}
	route := combinationRoute{index: r.SelectedIndex, channel: r.SelectedChannel}
	if !r.Resumed && !hasConversationHistory(info.Request) {
		var err *types.NewAPIError
		route, err = r.reserve(c, info)
		if err != nil {
			return nil, err
		}
	}
	if session := currentRelaySession(c); session != nil && session.LastChannelID == 0 {
		var err error
		route, err = r.claimSessionRoute(c, session, route)
		if err != nil {
			return nil, routeSelectionError(err)
		}
	}
	group := r.Members[route.index].Group
	r.AdmittedChannelID = route.channel.Id
	RecordGroupUserRequest(group, routing.Now(c))
	if route.channel.Id == r.SelectedChannel.Id && route.index == r.SelectedIndex {
		return nil, nil
	}
	model.ChannelRouteStep{Reason: "overflow", Group: group, Channel: route.channel.Id}.Record(c)
	groupChanged := route.index != r.SelectedIndex
	r.SelectedIndex, r.CurrentIndex, r.SelectedChannel = route.index, route.index, route.channel
	persistGroupCombinationRuntime(r)
	if !groupChanged {
		return route.channel, nil
	}
	model.GroupRouteStep{Reason: "overflow", Group: group, Rank: route.index + 1}.Record(c)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, group)
	info.UsingGroup = group
	if r.Source == groupCombinationSourceToken {
		common.SetContextKey(c, constant.ContextKeyTokenGroup, group)
		info.TokenGroup = group
	}
	return route.channel, nil
}

func (r *groupCombinationRuntime) claimSessionRoute(c *gin.Context, session *model.RelaySession, route combinationRoute) (combinationRoute, error) {
	group := r.Members[route.index].Group
	if err := session.ClaimRoute(group, route.channel.Id); err != nil {
		return combinationRoute{}, err
	}
	if session.LastChannelID == route.channel.Id && session.LastGroup == group {
		return route, nil
	}
	// Another request claimed this session first. Recheck eligibility, then
	// BeginRequestLog atomically rebinds the provisional lease to the winner.
	idx := slices.IndexFunc(r.Members, func(m ratio_setting.GroupCombinationMember) bool { return m.Group == session.LastGroup })
	if idx < 0 || ratio_setting.CheckGroupOpenAt(session.LastGroup, routing.Now(c)) != nil || !model.IsChannelEnabledForConcreteGroupModel(session.LastGroup, r.ModelName, session.LastChannelID) {
		return combinationRoute{}, errors.New("session channel unavailable")
	}
	ch, err := model.CacheGetChannel(session.LastChannelID)
	if err != nil || ch == nil || ch.Status != common.ChannelStatusEnabled || IsChannelBlockedForRequest(c, ch) {
		return combinationRoute{}, errors.New("session channel unavailable")
	}
	return combinationRoute{index: idx, channel: ch}, nil
}
