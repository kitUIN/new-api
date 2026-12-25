package service

import (
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/routing"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAttemptTerminalGuards(t *testing.T) {
	prev := common.RetryTimes
	common.RetryTimes = 4
	t.Cleanup(func() { common.RetryTimes = prev })
	for _, guard := range []string{"explicit", "locked", "skip", "written", "preamble", "deadline", "sent", "interrupted"} {
		t.Run(guard, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
			info := &relaycommon.RelayInfo{OriginModelName: "m", TokenGroup: "A"}
			err := types.NewErrorWithStatusCode(errors.New("dial"), types.ErrorCodeChannelResponsesWebSocketDialFailed, 502)
			switch guard {
			case "explicit":
				common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, "1")
			case "locked":
				c.Set(relaySessionContextKey, &model.RelaySession{LastGroup: "A", LastChannelID: 1})
			case "skip":
				err = types.NewError(errors.New("skip"), types.ErrorCodeChannelNoAvailableKey, types.ErrOptionWithSkipRetry())
			case "written":
				c.Writer.WriteHeaderNow()
			case "sent":
				info.UpstreamFrameSent = true
			case "preamble":
				info.ReceivedResponseCount = 1
			case "interrupted":
				info.ChannelMeta = &relaycommon.ChannelMeta{}
				info.CodexInterruptedUsage = &dto.Usage{}
			}
			p := NewRelayAttempts(c, info)
			if guard == "deadline" {
				p.Budget.Deadline = time.Now().Add(-time.Second)
			}
			require.False(t, p.Failed(info, 1, err))
			require.Empty(t, p.ExcludedChannelIDs)
		})
	}
}

func TestTaskAttemptUsesSameMemberBudget(t *testing.T) {
	setupGroupCombinationBreakerTest(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/videos", nil)
	r := routing.Begin(c, "default", "combo-a", "model-a")
	runtime := testGroupCombinationRuntimeContext(0)
	value, _ := runtime.Get(ginKeyGroupCombinationRuntime)
	pool := value.(*groupCombinationRuntime)
	pool.ModelName, pool.RootGroup, pool.Source = "model-a", "combo-a", groupCombinationSourceSetting
	c.Set(ginKeyGroupCombinationRuntime, pool)
	info := &relaycommon.RelayInfo{OriginModelName: "model-a", TokenGroup: "combo-a", TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
	p := NewRelayAttempts(c, info)
	err := types.NewErrorWithStatusCode(errors.New("failure"), types.ErrorCodeBadResponseStatusCode, 502)
	require.True(t, p.Failed(info, 1, err))
	require.Equal(t, 1, pool.CurrentIndex)
	require.Equal(t, 2, r.Decision.Attempt)
	require.Equal(t, 1, requireGroupCombinationBreakerStatus(t, mustGroupCombinationBreakerSummary(t), "group-a").ConsecutiveFailures)
	pool.SelectedIndex = 1
	p.Succeeded(info)
	require.Equal(t, 0, requireGroupCombinationBreakerStatus(t, mustGroupCombinationBreakerSummary(t), "group-b").ConsecutiveFailures)
}

func TestRuleChangeAffectsFutureDrawsOnly(t *testing.T) {
	setupGroupCombinationBreakerTest(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	route := routing.Begin(c, "default", RuleAutoGroupGemini, "m")
	route.Decision.ActualGroup = "A"
	common.SetContextKey(c, constant.ContextKeyAutoGroup, "A")
	state := &RuleAutoGroupRuntimeContext{Mode: RuleAutoGroupModeBalanced, Candidates: []string{"A", "B"}, SelectedGroup: "A", StateKey: t.Name() + time.Now().String(), TTL: time.Minute}
	common.SetContextKey(c, constant.ContextKeyRuleAutoGroupRuntime, state)
	require.False(t, RecordRuleAutoGroupResult(c, true, false, 11000, true))
	require.True(t, RecordRuleAutoGroupResult(c, true, false, 11000, true))
	require.Equal(t, "B", state.SelectedGroup)
	require.Equal(t, "A", common.GetContextKeyString(c, constant.ContextKeyAutoGroup))
	require.False(t, RecordRuleAutoGroupResult(c, false, true, 0, false))
	require.Zero(t, state.FailureCount)
	route.Decision.ActualGroup = "B"
	require.False(t, RecordRuleAutoGroupResult(c, false, true, 0, false))
	require.Equal(t, 1, state.FailureCount)
}
