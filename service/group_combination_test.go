package service

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestResolveGroupCombinationChannel(t *testing.T) {
	originalDB := model.DB
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	originalUsingSQLite := common.UsingSQLite
	originalUsingMySQL := common.UsingMySQL
	originalUsingPostgreSQL := common.UsingPostgreSQL
	originalCombinations := ratio_setting.GroupCombinations2JSONString()
	originalRatios := ratio_setting.GroupRatio2JSONString()
	originalSpecialRatios := ratio_setting.GroupGroupRatio2JSONString()
	groupCombinationBreakerMemoryMu.Lock()
	groupCombinationBreakerMemory = make(map[string]GroupCombinationBreakerState)
	groupCombinationBreakerMemoryMu.Unlock()
	t.Cleanup(func() {
		model.DB = originalDB
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		common.UsingSQLite = originalUsingSQLite
		common.UsingMySQL = originalUsingMySQL
		common.UsingPostgreSQL = originalUsingPostgreSQL
		require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(originalCombinations))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalRatios))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(originalSpecialRatios))
		groupCombinationBreakerMemoryMu.Lock()
		groupCombinationBreakerMemory = make(map[string]GroupCombinationBreakerState)
		groupCombinationBreakerMemoryMu.Unlock()
	})

	common.MemoryCacheEnabled = false
	common.UsingSQLite = true
	common.UsingMySQL = false
	common.UsingPostgreSQL = false
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}))
	highPriority := int64(10)
	lowPriority := int64(5)
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"codex":9,"cheap":0.14,"premium":0.4}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{}`))
	channels := []model.Channel{
		{Id: 12, Name: "virtual-root", Key: "test-root", Status: common.ChannelStatusEnabled, Models: "missing,gpt-5.6-luna", Group: "codex", Priority: &highPriority},
		{Id: 2, Name: "luna-primary", Key: "sk-luna-primary", Status: common.ChannelStatusEnabled, Models: "gpt-5.6-luna", Group: "cheap", Priority: &highPriority},
		{Id: 3, Name: "luna-fallback", Key: "sk-luna-fallback", Status: common.ChannelStatusEnabled, Models: "gpt-5.6-luna", Group: "cheap", Priority: &lowPriority, OtherSettings: `{"client_restrictions":{"claude_code":"deny"}}`},
		{Id: 4, Name: "sol-cheap", Key: "sk-sol-cheap", Status: common.ChannelStatusEnabled, Models: "gpt-5.6-sol", Group: "cheap", Priority: &highPriority},
		{Id: 7, Name: "sol", Key: "sk-sol", Status: common.ChannelStatusEnabled, Models: "gpt-5.6-sol", Group: "premium", Priority: &highPriority},
		{Id: 9, Name: "luna-premium", Key: "sk-luna-premium", Status: common.ChannelStatusEnabled, Models: "gpt-5.6-luna", Group: "premium", Priority: &highPriority},
	}
	for i := range channels {
		require.NoError(t, db.Create(&channels[i]).Error)
		require.NoError(t, channels[i].AddAbilities(nil))
	}
	require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(
		`{"codex":[{"group":"cheap","models":["gpt-5.6-luna"]},{"group":"premium","models":["gpt-5.6-luna","gpt-5.6-sol"]}]}`,
	))
	t.Run("channel affinity within the current member", testGroupCombinationChannelAffinity)

	channel, selectedGroup, enabled, err := ResolveGroupCombinationChannel("codex", "gpt-5.6-sol")
	require.NoError(t, err)
	require.True(t, enabled)
	require.Equal(t, "premium", selectedGroup)
	require.Equal(t, 7, channel.Id)

	_, _, enabled, err = ResolveGroupCombinationChannel("codex", "missing")
	require.True(t, enabled)
	require.ErrorContains(t, err, "成员分组均没有")
	require.False(t, model.IsGroupCombinationModelAvailable("codex", "missing"))
	require.False(t, model.IsGroupCombinationChannelAvailable("codex", "missing", 12))
	require.NotContains(t, model.GetGroupCombinationEnabledModels("codex"), "missing")
	_, foundRoot := ResolveGroupCombinationChannelGroup("codex", "missing", 12)
	require.False(t, foundRoot)
	abilities, err := model.GetAllEnableAbilityWithChannels()
	require.NoError(t, err)
	for _, ability := range abilities {
		if ability.Group == "codex" {
			require.NotEqual(t, 12, ability.ChannelId)
			require.NotEqual(t, "missing", ability.Model)
		}
	}

	channel, selectedGroup, enabled, err = ResolveGroupCombinationChannel("codex", "gpt-5.6-luna")
	require.NoError(t, err)
	require.True(t, enabled)
	require.Equal(t, "cheap", selectedGroup)
	require.Equal(t, 2, channel.Id)

	channel, selectedGroup, enabled, err = ResolveGroupCombinationChannelWithExclusions("codex", "gpt-5.6-luna", []int{2})
	require.NoError(t, err)
	require.True(t, enabled)
	require.Equal(t, "cheap", selectedGroup)
	require.Equal(t, 3, channel.Id)

	channel, selectedGroup, enabled, err = ResolveGroupCombinationChannelWithExclusions("codex", "gpt-5.6-luna", []int{2, 3})
	require.NoError(t, err)
	require.True(t, enabled)
	require.Equal(t, "premium", selectedGroup)
	require.Equal(t, 9, channel.Id)

	selectedGroup, found := ResolveGroupCombinationChannelGroup("codex", "gpt-5.6-luna", 9)
	require.True(t, found)
	require.Equal(t, "premium", selectedGroup)

	_, found = ResolveGroupCombinationChannelGroup("codex", "gpt-5.6-sol", 4)
	require.False(t, found)

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	retryParam := &RetryParam{
		Ctx:        ctx,
		TokenGroup: "codex",
		ModelName:  "gpt-5.6-luna",
		Retry:      common.GetPointer(0),
	}
	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(retryParam)
	require.NoError(t, err)
	require.Equal(t, "cheap", selectedGroup)
	require.Equal(t, "cheap", common.GetContextKeyString(ctx, constant.ContextKeyUsingGroup))
	require.Equal(t, "codex", common.GetContextKeyString(ctx, constant.ContextKeyGroupCombination))
	require.Equal(t, 2, channel.Id)
	info := &relaycommon.RelayInfo{TokenGroup: "codex", UsingGroup: common.GetContextKeyString(ctx, constant.ContextKeyUsingGroup)}
	info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(ctx, info)
	require.Equal(t, "cheap", info.UsingGroup)
	require.Equal(t, 0.14, info.PriceData.GroupRatioInfo.GroupRatio)

	// The combination must bill the selected member's promotion, including zero.
	timedConfig := ratio_setting.GetGroupRatioSetting().GroupTimedRatios
	originalTimed, err := common.Marshal(timedConfig)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, common.Unmarshal(originalTimed, timedConfig)) })
	require.NoError(t, common.Unmarshal([]byte(`{"cheap":[{"enabled":true,"ratio":0,"kind":"daily","start":"00:00","end":"24:00","remark":"member promotion"}]}`), timedConfig))
	require.NoError(t, helper.RefreshPricingForSelectedGroup(ctx, info, "cheap"))
	require.Zero(t, info.PriceData.GroupRatioInfo.GroupRatio)
	require.Equal(t, 0.14, info.PriceData.GroupRatioInfo.TimedRatio.OriginalRatio)
	require.Zero(t, GetUserGroupRatio("", "cheap"))
	snapshot := info.PriceData.GroupRatioInfo.TimedRatio
	info.ChannelMeta = &relaycommon.ChannelMeta{}
	other := GenerateTextOtherInfo(ctx, info, 1, 0, 1, 0, 1, -1, -1)
	require.Equal(t, snapshot, other["timed_group_ratio"])
	require.NoError(t, common.Unmarshal([]byte(`{}`), timedConfig))
	require.Equal(t, "member promotion", snapshot.Remark)

	retryParam.ExcludeChannel(2)
	retryParam.ExcludeChannel(3)
	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(retryParam)
	require.NoError(t, err)
	require.Equal(t, "premium", selectedGroup)
	require.Equal(t, "premium", common.GetContextKeyString(ctx, constant.ContextKeyUsingGroup))
	require.Equal(t, "codex", common.GetContextKeyString(ctx, constant.ContextKeyGroupCombination))
	require.Equal(t, 9, channel.Id)
	require.NoError(t, helper.RefreshPricingForSelectedGroup(ctx, info, selectedGroup))
	require.Equal(t, "premium", info.UsingGroup)
	require.Equal(t, "codex", info.TokenGroup)
	require.Equal(t, 0.4, info.PriceData.GroupRatioInfo.GroupRatio)
	require.Nil(t, info.PriceData.GroupRatioInfo.TimedRatio)

	channel, selectedGroup, enabled, err = ResolveGroupCombinationChannel("default", "gpt-5.6-sol")
	require.NoError(t, err)
	require.False(t, enabled)
	require.Empty(t, selectedGroup)
	require.Nil(t, channel)

	require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(
		`{"cheap":[{"group":"premium","models":["gpt-5.6-luna"]},{"group":"cheap","models":["gpt-5.6-luna"]}]}`,
	))

	// Models without an explicit override keep using the original group.
	channel, selectedGroup, enabled, err = ResolveGroupCombinationChannel("cheap", "gpt-5.6-sol")
	require.NoError(t, err)
	require.True(t, enabled)
	require.Equal(t, "cheap", selectedGroup)
	require.Equal(t, 4, channel.Id)
	require.True(t, model.IsGroupCombinationModelAvailable("cheap", "gpt-5.6-sol"))
	require.Contains(t, model.GetGroupCombinationEnabledModels("cheap"), "gpt-5.6-sol")

	// A retryable failure advances to the original group and the same session
	// starts from that downgraded member on subsequent requests.
	sessionSuffix := fmt.Sprintf("%s-%d", t.Name(), time.Now().UnixNano())
	ctx, _ = gin.CreateTestContext(httptest.NewRecorder())
	setChannelAffinityContext(ctx, channelAffinityMeta{
		CacheKeySuffix: sessionSuffix,
		TTLSeconds:     60,
	})
	retryParam = &RetryParam{
		Ctx:        ctx,
		TokenGroup: "cheap",
		ModelName:  "gpt-5.6-luna",
		Retry:      common.GetPointer(0),
	}
	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(retryParam)
	require.NoError(t, err)
	require.Equal(t, "premium", selectedGroup)
	require.Equal(t, 9, channel.Id)
	recordCombinationFailure(ctx)
	require.True(t, PrepareGroupCombinationFailover(ctx, retryParam))

	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(retryParam)
	require.NoError(t, err)
	require.Equal(t, "cheap", selectedGroup)
	require.Equal(t, 2, channel.Id)

	runtime, ok := ctx.Get(ginKeyGroupCombinationRuntime)
	require.True(t, ok)
	cacheKey := runtime.(*groupCombinationRuntime).CacheKey
	t.Cleanup(func() {
		_, _ = getGroupCombinationSessionCache().DeleteMany([]string{cacheKey})
	})

	nextCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	setChannelAffinityContext(nextCtx, channelAffinityMeta{
		CacheKeySuffix: sessionSuffix,
		TTLSeconds:     60,
	})
	nextRetryParam := &RetryParam{
		Ctx:        nextCtx,
		TokenGroup: "cheap",
		ModelName:  "gpt-5.6-luna",
		Retry:      common.GetPointer(0),
	}
	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(nextRetryParam)
	require.NoError(t, err)
	require.Equal(t, "cheap", selectedGroup)
	require.Equal(t, 2, channel.Id)

	otherSessionCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	setChannelAffinityContext(otherSessionCtx, channelAffinityMeta{
		CacheKeySuffix: sessionSuffix + "-other",
		TTLSeconds:     60,
	})
	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(&RetryParam{
		Ctx:        otherSessionCtx,
		TokenGroup: "cheap",
		ModelName:  "gpt-5.6-luna",
		Retry:      common.GetPointer(0),
	})
	require.NoError(t, err)
	require.Equal(t, "premium", selectedGroup)
	require.Equal(t, 9, channel.Id)

	// The fifth real failover still reaches the next member while opening the
	// breaker for subsequent sessions.
	_, err = ResetGroupCombinationCircuitBreaker("premium")
	require.NoError(t, err)
	for failure := 0; failure < GroupCombinationBreakerFailureThreshold-1; failure++ {
		_, _, err = updateGroupCombinationBreakerState("premium", false)
		require.NoError(t, err)
	}
	fifthFailureCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	fifthFailureRetryParam := &RetryParam{
		Ctx:        fifthFailureCtx,
		TokenGroup: "cheap",
		ModelName:  "gpt-5.6-luna",
		Retry:      common.GetPointer(0),
	}
	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(fifthFailureRetryParam)
	require.NoError(t, err)
	require.Equal(t, "premium", selectedGroup)
	recordCombinationFailure(fifthFailureCtx)
	require.True(t, PrepareGroupCombinationFailover(fifthFailureCtx, fifthFailureRetryParam))
	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(fifthFailureRetryParam)
	require.NoError(t, err)
	require.Equal(t, "cheap", selectedGroup)
	require.Equal(t, 2, channel.Id)

	breakerCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(&RetryParam{
		Ctx:        breakerCtx,
		TokenGroup: "cheap",
		ModelName:  "gpt-5.6-luna",
		Retry:      common.GetPointer(0),
	})
	require.NoError(t, err)
	require.Equal(t, "cheap", selectedGroup)
	require.Equal(t, 2, channel.Id)

	// Direct requests to the concrete member group are unaffected.
	channel, err = model.GetRandomSatisfiedChannel("premium", "gpt-5.6-luna", 0)
	require.NoError(t, err)
	require.Equal(t, 9, channel.Id)

	_, err = ResetGroupCombinationCircuitBreaker("premium")
	require.NoError(t, err)
	freshCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(&RetryParam{
		Ctx:        freshCtx,
		TokenGroup: "cheap",
		ModelName:  "gpt-5.6-luna",
		Retry:      common.GetPointer(0),
	})
	require.NoError(t, err)
	require.Equal(t, "premium", selectedGroup)
	require.Equal(t, 9, channel.Id)

	// The session that failed over earlier remains pinned after the global reset.
	channel, selectedGroup, err = CacheGetRandomSatisfiedChannel(nextRetryParam)
	require.NoError(t, err)
	require.Equal(t, "cheap", selectedGroup)
	require.Equal(t, 2, channel.Id)

	// Legacy definitions retain their exact model-to-channel semantics.
	require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(
		`{"legacy":{"gpt-5.6-sol":7}}`,
	))
	channel, selectedGroup, enabled, err = ResolveGroupCombinationChannel("legacy", "gpt-5.6-sol")
	require.NoError(t, err)
	require.True(t, enabled)
	require.Equal(t, "legacy", selectedGroup)
	require.Equal(t, 7, channel.Id)
	require.True(t, model.IsGroupCombinationModelAvailable("legacy", "gpt-5.6-sol"))
	require.True(t, model.IsGroupCombinationChannelAvailable("legacy", "gpt-5.6-sol", 7))
	require.False(t, model.IsGroupCombinationChannelAvailable("legacy", "gpt-5.6-sol", 4))

	selectedGroup, found = ResolveGroupCombinationChannelGroup("legacy", "gpt-5.6-sol", 7)
	require.True(t, found)
	require.Equal(t, "legacy", selectedGroup)
	_, _, enabled, err = ResolveGroupCombinationChannelWithExclusions("legacy", "gpt-5.6-sol", []int{7})
	require.True(t, enabled)
	require.ErrorContains(t, err, "固定渠道 #7 已被排除")
}

func testGroupCombinationChannelAffinity(t *testing.T) {
	const group, modelName = "codex", "gpt-5.6-luna"
	body := fmt.Sprintf(`{"prompt_cache_key":"combo-%d"}`, time.Now().UnixNano())
	request := func() *RetryParam {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
		t.Cleanup(func() { common.CleanupBodyStorage(c) })
		EnsureChannelAffinitySessionKey(c, modelName, group)
		return &RetryParam{Ctx: c, TokenGroup: group, ModelName: modelName}
	}
	checkRoute := func(p *RetryParam, wantGroup string, wantID int) {
		t.Helper()
		channel, selectedGroup, err := CacheGetRandomSatisfiedChannel(p)
		require.NoError(t, err)
		require.Equal(t, wantGroup, selectedGroup)
		require.Equal(t, wantID, channel.Id)
	}

	// Only the lower-priority channel is eligible on the first request.
	first := request()
	first.ExcludeChannel(2)
	checkRoute(first, "cheap", 3)
	RecordChannelAffinity(first.Ctx, 3)

	next := request()
	checkRoute(next, "cheap", 3)
	admin := map[string]interface{}{}
	AppendChannelAffinityAdminInfo(next.Ctx, admin)
	hit := admin["channel_affinity"].(map[string]interface{})
	require.Equal(t, 3, hit["channel_id"])
	require.Equal(t, "cheap", hit["selected_group"])
	require.False(t, ShouldSkipRetryAfterChannelAffinityFailure(next.Ctx))

	blocked := request()
	blocked.Ctx.Request.Header.Set("User-Agent", "claude-cli/2.0")
	checkRoute(blocked, "cheap", 2)
	next.ExcludeChannel(3)
	checkRoute(next, "cheap", 2)

	// A cached channel in a later member cannot bypass the first eligible member.
	RecordChannelAffinity(first.Ctx, 9)
	checkRoute(request(), "cheap", 2)
}

func TestGroupCombinationRatioUsesMemberGroups(t *testing.T) {
	originalRatios := ratio_setting.GroupRatio2JSONString()
	originalGroupRatios := ratio_setting.GroupGroupRatio2JSONString()
	originalCombinations := ratio_setting.GroupCombinations2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalRatios))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(originalGroupRatios))
		require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(originalCombinations))
	})

	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"combo":9,"cheap":0.2,"premium":0.5}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"vip":{"premium":0.4}}`))
	require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(`{"combo":[{"group":"cheap","models":["luna"]},{"group":"premium","models":["luna","sol"]}]}`))

	ratio, ratioRange := getGroupCombinationRatio("vip", "combo")
	require.Equal(t, "0.2x~0.4x", ratio)
	require.Equal(t, 0.2, ratioRange.Min)
	require.Equal(t, 0.4, ratioRange.Max)

	ratio, ratioRange = getGroupCombinationRatio("vip", "cheap")
	require.Equal(t, 0.2, ratio)
	require.Nil(t, ratioRange)
}
