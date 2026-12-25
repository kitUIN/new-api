package service

import (
	"github.com/QuantumNous/new-api/internal/gateway"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/routing"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// NewRelayAttempts snapshots the budget once, after the initial capacity draw.
func NewRelayAttempts(c *gin.Context, info *relaycommon.RelayInfo) *RetryParam {
	members := 1
	if r := overflowRuntime(c); r != nil {
		members = len(r.Members) - r.CurrentIndex
	}
	if rule, ok := GetRuleAutoGroupRuntime(c); ok {
		members = len(rule.Candidates) - rule.CurrentIndex
	}
	ctx := routing.From(c)
	selector := info.TokenGroup
	if ctx != nil && ctx.Decision.Selector != "" {
		selector = ctx.Decision.Selector
	}
	if ctx != nil && selector == "auto" && common.GetContextKeyBool(c, constant.ContextKeyTokenCrossGroupRetry) {
		members = len(ctx.AutoGroups) - common.GetContextKeyInt(c, constant.ContextKeyAutoGroupIndex)
	}
	policy := routing.RetryPolicy{Retries: common.RetryTimes, Limit: common.RelayMaxAttempts, Window: time.Duration(common.RelayRetryWindowSeconds) * time.Second}
	if ctx != nil {
		if ctx.Policy == nil {
			snapshot := policy
			ctx.Policy = &snapshot
		}
		policy = *ctx.Policy
	}
	limit := policy.Limit
	if ShouldSkipRetryAfterChannelAffinityFailure(c) || common.GetContextKeyString(c, constant.ContextKeyTokenSpecificChannelId) != "" {
		limit = 1
	}
	budget := routing.NewBudget(routing.Now(c), policy.Retries, members, limit, policy.Window)
	if ctx != nil {
		ctx.Decision.MaxAttempts = budget.Limit
		ctx.Decision.Attempt = 1
	}
	return &RetryParam{Ctx: c, TokenGroup: selector, ModelName: info.OriginModelName, Budget: budget}
}

func recordCombinationFailure(c *gin.Context) {
	if c == nil {
		return
	}
	r := overflowRuntime(c)
	if r == nil || r.Source == "" || r.SelectedIndex < 0 || r.SelectedIndex >= len(r.Members) {
		return
	}
	recordGroupCombinationRuntimeMemberFailure(r, r.Members[r.SelectedIndex].Group)
}

// Failed updates member health once per attempt. Retryability and health are
// independent (e.g. 429 can be retried but must not trip the circuit).
func (p *RetryParam) Failed(info *relaycommon.RelayInfo, channelID int, err *types.NewAPIError) bool {
	c := p.Ctx
	p.lastFailure = err
	if c.Request.Context().Err() != nil {
		p.lastFailure = nil
		return false
	}
	if info.ChannelMeta != nil && info.CodexInterruptedUsage != nil {
		p.DiscardFailure()
		return false
	}
	retryable := routing.Retryable(err, info.TaskRelayInfo != nil)
	breakerFailure := routing.BreakerFailure(err)
	completed := p.GetRetry() + 1
	ordinary := completed < p.Budget.Ordinary
	transport := gateway.Transport{ResponseStarted: info.HasSendResponse(), FrameSent: info.UpstreamFrameSent,
		HTTPWritten: info.ClientWs == nil && c.Writer != nil && c.Writer.Written()}
	withinBudget := p.Budget.AllowsNext(completed, routing.Now(c))
	canRetry := transport.CanRetry(retryable, withinBudget, ShouldSkipRetryAfterChannelAffinityFailure(c) || common.GetContextKeyString(c, constant.ContextKeyTokenSpecificChannelId) != "")
	switched := false
	if !model.SkipRelayHealthStats(c, info, err) {
		if breakerFailure {
			recordCombinationFailure(c)
		}
		if (!ordinary || !canRetry) && !info.HasSendResponse() {
			switched = RecordRuleAutoGroupResult(c, false, breakerFailure, 0, false)
		}
	}
	if !canRetry {
		if retryable && !withinBudget {
			routing.Exhausted()
		}
		return false
	}
	if (info.TaskRelayInfo == nil || info.LockedChannel == nil) && PrepareGroupCombinationFailover(c, p) {
		switched = true
	}
	if !ordinary && !switched && !(p.TokenGroup == "auto" && common.GetContextKeyBool(c, constant.ContextKeyTokenCrossGroupRetry)) {
		return false
	}
	routing.Retry()
	p.ExcludeChannel(channelID)
	p.IncreaseRetry()
	info.RetryIndex = p.GetRetry()
	if ctx := routing.From(c); ctx != nil {
		ctx.Decision.Attempt = p.GetRetry() + 1
	}
	return true
}

// DiscardFailure drops a pending attempt on local rejection, interruption
// or a successful WebSocket handshake. Each WS round reports separately.
func (p *RetryParam) DiscardFailure() { p.lastFailure = nil }

func (p *RetryParam) Succeeded(info *relaycommon.RelayInfo) {
	p.lastFailure = nil
	RecordRelayGroupOutcome(p.Ctx, info, nil)
}

// FinishFailure runs once after the loop, even when the next draw found no
// channel. Never replace the last upstream outcome with a local lookup error.
func (p *RetryParam) FinishFailure(info *relaycommon.RelayInfo) {
	if err := p.lastFailure; err != nil && !model.SkipRelayHealthStats(p.Ctx, info, err) && p.Ctx.Request.Context().Err() == nil {
		RecordSessionGroupFailoverResult(p.Ctx, false)
	}
	p.lastFailure = nil
}

func (p *RetryParam) SelectionError(err *types.NewAPIError) *types.NewAPIError {
	if err != nil && err.GetErrorCode() == types.ErrorCodeGetChannelFailed && p.lastFailure != nil {
		if ctx := routing.From(p.Ctx); ctx != nil {
			ctx.Decision.Attempt = p.GetRetry()
		}
		return p.lastFailure
	}
	// A local rejection (including admission 429) is not a terminal upstream error.
	p.lastFailure = nil
	return err
}
