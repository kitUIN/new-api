package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDistributeChannelAccess(t *testing.T) {
	for _, tc := range []struct {
		name, settings, blockedUA, allowedUA string
		errorCode                            types.ErrorCode
	}{
		{"disabled user", `{"disabled_user_ids":[7,42],"client_restrictions":{"codex":"allow_only"}}`, "codex_cli_rs/1.0", "codex_cli_rs/1.0", types.ErrorCodeUserNotAllowed},
		{"legacy Claude Code", `{"disable_claude_code":true}`, "claude-cli/2.0", "Anthropic/JS 0.67.0", types.ErrorCodeClaudeCodeNotAllowed},
		{"deny Codex", `{"client_restrictions":{"codex":"deny"}}`, "codex_cli_rs/1.0", "OpenAI/Python 1.0", types.ErrorCodeClientNotAllowed},
		{"only Codex", `{"client_restrictions":{"codex":"allow_only"}}`, "", "codex_cli_rs/1.0", types.ErrorCodeClientNotAllowed},
		{"only both", `{"client_restrictions":{"codex":"allow_only","claude_code":"allow_only"}}`, "OpenAI/Python 1.0", "claude-cli/2.0", types.ErrorCodeClientNotAllowed},
		{"mixed rules", `{"client_restrictions":{"codex":"deny","claude_code":"allow_only"}}`, "codex_cli_rs/1.0", "claude-cli/2.0", types.ErrorCodeClientNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testDistributeChannelAccess(t, tc.settings, tc.blockedUA, tc.allowedUA, tc.errorCode)
		})
	}
}

func testDistributeChannelAccess(t *testing.T, settingsJSON, blockedUA, allowedUA string, errorCode types.ErrorCode) {
	require.NoError(t, i18n.Init())
	originalDB, originalCache := model.DB, common.MemoryCacheEnabled
	originalSQLite, originalMySQL, originalPostgres := common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL
	originalCombinations := ratio_setting.GroupCombinations2JSONString()
	affinitySetting := operation_setting.GetChannelAffinitySetting()
	originalAffinity := *affinitySetting
	*affinitySetting = operation_setting.ChannelAffinitySetting{
		Enabled: true, DefaultTTLSeconds: 60,
		Rules: []operation_setting.ChannelAffinityRule{{
			Name: "client restriction test", ModelRegex: []string{"^claude-test$"},
			KeySources:        []operation_setting.ChannelAffinityKeySource{{Type: "context_string", Key: "client_test_session"}},
			IncludeUsingGroup: true,
		}},
	}
	t.Cleanup(func() {
		*affinitySetting = originalAffinity
		model.DB, common.MemoryCacheEnabled = originalDB, originalCache
		common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL = originalSQLite, originalMySQL, originalPostgres
		require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(originalCombinations))
	})
	common.MemoryCacheEnabled = false
	common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL = true, false, false
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}))
	channel := &model.Channel{Id: 1, Type: constant.ChannelTypeAnthropic, Key: "test-key", Status: common.ChannelStatusEnabled, Group: "client-test,client-blocked", Models: "claude-test", Priority: common.GetPointer(int64(10)), OtherSettings: settingsJSON}
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, channel.AddAbilities(nil))
	allowed := &model.Channel{Id: 2, Type: constant.ChannelTypeAnthropic, Key: "test-key", Status: common.ChannelStatusEnabled, Group: "client-test", Models: "claude-test", Priority: common.GetPointer(int64(5))}
	require.NoError(t, db.Create(allowed).Error)
	require.NoError(t, allowed.AddAbilities(nil))
	require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(`{"client-fixed":{"claude-test":1}}`))

	for _, tc := range []struct {
		name, userAgent, group, specific string
		userID                           int
		affinity                         bool
		status                           int
	}{
		{name: "explicit channel", userID: 42, userAgent: blockedUA, group: "client-test", specific: "1", status: http.StatusForbidden},
		{name: "legacy fixed route", userID: 42, userAgent: blockedUA, group: "client-fixed", status: http.StatusForbidden},
		{name: "automatic all blocked", userID: 42, userAgent: blockedUA, group: "client-blocked", status: http.StatusServiceUnavailable},
		{name: "automatic skips blocked", userID: 42, userAgent: blockedUA, group: "client-test", status: http.StatusOK},
		{name: "affinity skips blocked", userID: 42, userAgent: blockedUA, group: "client-test", status: http.StatusOK, affinity: true},
		{name: "allowed request", userID: 43, userAgent: allowedUA, group: "client-test", specific: "1", status: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"claude-test"}`))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("User-Agent", tc.userAgent)
			common.SetContextKey(c, constant.ContextKeyUserId, tc.userID)
			common.SetContextKey(c, constant.ContextKeyUsingGroup, tc.group)
			if tc.affinity {
				c.Set("client_test_session", t.Name())
				service.GetPreferredChannelByAffinity(c, "claude-test", tc.group)
				service.RecordChannelAffinity(c, channel.Id)
				preferredID, found := service.GetPreferredChannelByAffinity(c, "claude-test", tc.group)
				require.True(t, found)
				require.Equal(t, channel.Id, preferredID)
			}
			if tc.specific != "" {
				common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, tc.specific)
			}
			Distribute()(c)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.status == http.StatusOK {
				require.False(t, c.IsAborted())
				require.Equal(t, "test-key", c.GetString("channel_key"))
				if tc.specific == "" {
					require.Equal(t, allowed.Id, c.GetInt("channel_id"))
				}
			} else {
				require.True(t, c.IsAborted())
				require.Empty(t, c.GetString("channel_key"))
			}
			if tc.status == http.StatusForbidden {
				require.Contains(t, w.Body.String(), string(errorCode))
			}
		})
	}

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	c.Request.Header.Set("User-Agent", blockedUA)
	common.SetContextKey(c, constant.ContextKeyUserId, 42)
	setupErr := SetupContextForSelectedChannel(c, channel, "claude-test")
	require.NotNil(t, setupErr)
	require.Equal(t, http.StatusForbidden, setupErr.StatusCode)
	require.True(t, types.IsSkipRetryError(setupErr))
}

func TestOpenAIAccountSetupFailover(t *testing.T) {
	require.NoError(t, i18n.Init())
	oldDB, oldCache, oldSQLite := model.DB, common.MemoryCacheEnabled, common.UsingSQLite
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	model.DB, common.MemoryCacheEnabled, common.UsingSQLite = db, false, true
	t.Cleanup(func() {
		model.DB, common.MemoryCacheEnabled, common.UsingSQLite = oldDB, oldCache, oldSQLite
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.OpenAIAccount{}, &model.Channel{}, &model.Ability{}))
	a := model.OpenAIAccount{Identity: "unreadable", Credential: "broken"}
	require.NoError(t, db.Create(&a).Error)
	for id := 1; id <= 4; id++ {
		ch := &model.Channel{Id: id, Type: constant.ChannelTypeCodex, OpenAIAccountID: a.ID, BaseURL: common.GetPointer("https://chatgpt.com"), Group: "pool", Models: "test", Status: common.ChannelStatusEnabled, Priority: common.GetPointer(int64(10 - id))}
		if id >= 3 {
			ch.OpenAIAccountID = 0
			ch.Type = constant.ChannelTypeOpenAI
			ch.Key = "healthy"
		}
		require.NoError(t, db.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
	}
	for _, fixed := range []bool{true, false} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"test","input":"hi"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "pool")
		if fixed {
			common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, "1")
		}
		Distribute()(c)
		if fixed {
			require.Equal(t, 503, rec.Code)
			continue
		}
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.True(t, service.OpenAIAccountExcluded(c, a.ID))
		require.Equal(t, 3, c.GetInt("channel_id"))
		require.Equal(t, "healthy", c.GetString("channel_key"))
		require.Zero(t, common.GetContextKeyInt(c, constant.ContextKeyChannelOpenAIAccountID))

		// The first healthy channel is full. The pending admission must now
		// start at channel 3 and rotate to 4, skipping the failed account.
		oldRedis, oldLogs := common.RedisEnabled, common.LogConsumeEnabled
		oldMode, policy := setting.GroupOverflowAtCapacityEnabled.Swap(true), setting.RelayConcurrencyJSON()
		common.RedisEnabled, common.LogConsumeEnabled = false, false
		t.Cleanup(func() {
			common.RedisEnabled, common.LogConsumeEnabled = oldRedis, oldLogs
			setting.GroupOverflowAtCapacityEnabled.Store(oldMode)
			require.NoError(t, setting.UpdateRelayConcurrency(policy))
		})
		require.NoError(t, setting.UpdateRelayConcurrency(`{"channel_default":1,"queue_limit":0}`))
		busy, _ := gin.CreateTestContext(httptest.NewRecorder())
		busy.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		first := &relaycommon.RelayInfo{UserId: 1, UsingGroup: "pool"}
		slot, apiErr := model.ReserveRelayRoute(busy, first, "pool", 3, nil, false)
		defer model.FinishRequestLog(busy, first, nil)
		require.Nil(t, apiErr)
		require.True(t, slot.Accepted)
		info := &relaycommon.RelayInfo{UserId: 2, UsingGroup: "pool", OriginModelName: "test"}
		next, apiErr := service.ReserveGroupRoute(c, info)
		defer model.FinishRequestLog(c, info, nil)
		require.Nil(t, apiErr)
		require.NotNil(t, next)
		require.Equal(t, 4, next.Id)
		require.False(t, service.PendingGroupRoute(c))
	}
}
