package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDistributedRouteLog(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.BillingOperation{}, &model.UsageJournal{}, &model.Log{}))
	memory, logging := common.MemoryCacheEnabled, common.LogConsumeEnabled
	oldGroups, oldRatios := setting.UserUsableGroups2JSONString(), ratio_setting.GroupRatio2JSONString()
	oldCombinations, oldAuto := ratio_setting.GroupCombinations2JSONString(), setting.AutoGroups2JsonString()
	oldOrder, oldRules := setting.AutoGroupOrderType, setting.RuleAutoGroupsEnabled()
	t.Cleanup(func() {
		common.MemoryCacheEnabled, common.LogConsumeEnabled = memory, logging
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
		require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(oldCombinations))
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(oldAuto))
		setting.UpdateAutoGroupOrderType(oldOrder)
		setting.SetRuleAutoGroupsEnabled(oldRules)
	})
	common.MemoryCacheEnabled, common.LogConsumeEnabled = false, true
	setting.SetRuleAutoGroupsEnabled(true)
	setting.UpdateAutoGroupOrderType(setting.AutoGroupOrderTypeRatioAsc)
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"codex-a":"A","codex-b":"B"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"codex-a":0.1,"codex-b":0,"combo":1}`))
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["codex-a","codex-b"]`))
	const members = `[{"group":"other-model","models":["other"]},{"group":"codex-a","models":["m"]},{"group":"codex-b","models":["m"]}]`
	require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(`{"combo":`+members+`}`))
	ch := &model.Channel{Id: 19, Group: "codex-b", Models: "m", Status: common.ChannelStatusEnabled, Type: constant.ChannelTypeOpenAI, Key: "private-test-credential"}
	require.NoError(t, model.DB.Create(ch).Error)
	require.NoError(t, ch.AddAbilities(nil))
	for _, tc := range []struct{ name, group, reasons, method string }{
		{"user", "", "user", "priority"},
		{"fixed", "codex-b", "token", "priority"},
		{"combination", "combo", "token,combination,model_mismatch,unavailable,member", "priority"},
		{"model combination", "codex-a", "model_combination,model_mismatch,unavailable,member", "priority"},
		{"auto", "auto", "token,auto_ratio", "priority"},
		{"rule", constant.RuleAutoGroupCodex, "token,rule_ratio", "priority"},
		{"specified", "combo", "token,combination,direct_member", "specified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"m"}`))
			c.Request.Header.Set("Content-Type", "application/json")
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			common.SetContextKey(c, constant.ContextKeyUserGroup, "codex-b")
			common.SetContextKey(c, constant.ContextKeyUsingGroup, common.GetStringIfEmpty(tc.group, "codex-b"))
			common.SetContextKey(c, constant.ContextKeyTokenGroup, tc.group)
			if tc.name == "model combination" {
				common.SetContextKey(c, constant.ContextKeyTokenModelGroupCombinationEnabled, true)
				common.SetContextKey(c, constant.ContextKeyTokenModelGroupCombinationGroups, members)
			}
			if tc.name == "specified" {
				common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, "19")
			}
			middleware.Distribute()(c)
			require.False(t, c.IsAborted(), w.Body.String())
			group := common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
			if group == "" {
				group = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
			}
			require.Equal(t, "codex-b", group)
			model.RecordConsumeLog(c, 42, model.RecordConsumeLogParams{Group: group, ModelName: "m", ChannelId: c.GetInt("channel_id")})
			var log model.Log
			require.NoError(t, model.LOG_DB.Last(&log).Error)
			require.NotContains(t, log.Other, ch.Key)
			var reasons []string
			for _, step := range gjson.Get(log.Other, "group_route").Array() {
				reasons = append(reasons, step.Get("reason").String())
			}
			require.Equal(t, strings.Split(tc.reasons, ","), reasons)
			require.Equal(t, tc.method, gjson.Get(log.Other, "admin_info.channel_route.0.reason").String())
			require.EqualValues(t, 19, gjson.Get(log.Other, "admin_info.channel_route.0.channel").Int())
			if tc.name == "auto" || tc.name == "rule" {
				require.Equal(t, "0", gjson.Get(log.Other, "group_route.1.ratio").Raw)
			}
		})
	}
}
