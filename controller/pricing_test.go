package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGetPricingExcludesUserGroups(t *testing.T) {
	db := setupModelGroupCombinationControllerTest(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		model.InvalidatePricingCache()
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Model{}, &model.Vendor{}, &model.User{}))

	for _, config := range []struct {
		original string
		value    string
		update   func(string) error
	}{
		{setting.UserUsableGroups2JSONString(), `{"group-a":"Billing","group-b":"User","free":"Free","removed":"Old","__disabled_description__:closed":"Closed"}`, setting.UpdateUserUsableGroupsByJSONString},
		{ratio_setting.GroupRatio2JSONString(), `{"group-a":2,"group-b":1,"user-own":1,"free":1,"closed":1}`, ratio_setting.UpdateGroupRatioByJSONString},
		{ratio_setting.GroupTypes2JSONString(), `{"group-b":"user","user-own":"user","free":"billing"}`, ratio_setting.UpdateGroupTypesByJSONString},
		{ratio_setting.GroupGroupRatio2JSONString(), `{"user-own":{"group-a":1.25}}`, ratio_setting.UpdateGroupGroupRatioByJSONString},
		{setting.AutoGroups2JsonString(), `["group-b","group-a","user-own","removed","closed","old-grant"]`, setting.UpdateAutoGroupsByJsonString},
		{ratio_setting.GroupCombinations2JSONString(), `{}`, ratio_setting.UpdateGroupCombinationsByJSONString},
	} {
		t.Cleanup(func() { require.NoError(t, config.update(config.original)) })
		require.NoError(t, config.update(config.value))
	}
	special := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup
	oldSpecial := special.ReadAll()
	special.Clear()
	t.Cleanup(func() { special.Clear(); special.AddAll(oldSpecial) })
	special.Set("user-own", map[string]string{"+:old-grant": "Deleted special group"})
	timed := ratio_setting.GetGroupRatioSetting().GroupTimedRatios
	oldTimed, err := common.Marshal(timed)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, common.Unmarshal(oldTimed, timed)) })
	require.NoError(t, common.UnmarshalJsonStr(`{
		"group-b":[{"enabled":true,"ratio":0.2,"kind":"daily","start":"00:00","end":"24:00"}],
		"user-own":[{"enabled":true,"ratio":0.3,"kind":"daily","start":"00:00","end":"24:00"}],
		"free":[{"enabled":true,"ratio":0,"kind":"daily","start":"00:00","end":"24:00"}]
	}`, timed))
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = oldRedis })
	user := model.User{Username: "pricing-user", Group: "user-own"}
	require.NoError(t, db.Create(&user).Error)
	closed := model.User{Username: "pricing-closed", Group: "closed", AffCode: "closed"}
	require.NoError(t, db.Create(&closed).Error)
	// Old channel bindings can outlive a group's removal or deactivation.
	for _, group := range []string{"user-own", "removed", "closed", "old-grant"} {
		require.NoError(t, db.Create(&model.Ability{Group: group, Model: group + "-only", ChannelId: 1, Enabled: true}).Error)
	}
	model.RefreshPricing()

	for _, tc := range []struct {
		name  string
		id    int
		ratio float64
	}{
		{"anonymous", 0, 2},
		{"authenticated", user.Id, 1.25},
		{"disabled account group", closed.Id, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/api/pricing", nil)
			if tc.id != 0 {
				ctx.Set("id", tc.id)
			}
			GetPricing(ctx)
			require.Equal(t, http.StatusOK, recorder.Code)
			var response struct {
				Success         bool                                      `json:"success"`
				Data            []model.Pricing                           `json:"data"`
				UsableGroup     map[string]string                         `json:"usable_group"`
				GroupRatio      map[string]float64                        `json:"group_ratio"`
				GroupTimedRatio map[string]*types.GroupTimedRatioSnapshot `json:"group_timed_ratio"`
				AutoGroups      []string                                  `json:"auto_groups"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.True(t, response.Success)
			require.Equal(t, map[string]string{"group-a": "Billing", "free": "Free"}, response.UsableGroup)
			require.Equal(t, map[string]float64{"group-a": tc.ratio, "free": 0}, response.GroupRatio)
			require.Len(t, response.GroupTimedRatio, 1)
			require.NotNil(t, response.GroupTimedRatio["free"])
			require.Equal(t, 1.0, response.GroupTimedRatio["free"].OriginalRatio)
			require.Equal(t, []string{"group-a"}, response.AutoGroups)
			require.Len(t, response.Data, 2)
			for _, item := range response.Data {
				require.Equal(t, []string{"group-a"}, item.EnableGroup)
			}
		})
	}

	// Filtering the public response must not change routing data in the shared cache.
	for _, item := range model.GetPricing() {
		if item.ModelName == "shared-model" {
			require.ElementsMatch(t, []string{"group-a", "group-b"}, item.EnableGroup)
		}
	}
}

func TestFilterPricingByUsableGroups(t *testing.T) {
	tests := []struct {
		name   string
		groups []string
		usable map[string]string
		want   []string
	}{
		{
			name:   "remove unavailable groups from a visible model",
			groups: []string{"disabled", "enabled", "hidden", "authorized"},
			usable: map[string]string{"enabled": "", "authorized": ""},
			want:   []string{"enabled", "authorized"},
		},
		{
			name:   "omit models with only unavailable groups",
			groups: []string{"disabled"},
			usable: map[string]string{"enabled": ""},
		},
		{
			name:   "omit models without groups",
			usable: map[string]string{"enabled": ""},
		},
		{
			name:   "preserve available group order",
			groups: []string{"second", "first"},
			usable: map[string]string{"first": "", "second": ""},
			want:   []string{"second", "first"},
		},
		{
			name:   "preserve wildcard while removing unavailable named groups",
			groups: []string{"disabled", "all", "enabled"},
			usable: map[string]string{"enabled": ""},
			want:   []string{"all", "enabled"},
		},
		{
			name:   "wildcard does not require a named group match",
			groups: []string{"all"},
			usable: map[string]string{"enabled": ""},
			want:   []string{"all"},
		},
		{
			name:   "no usable groups hides wildcard models too",
			groups: []string{"all", "enabled"},
			usable: map[string]string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := model.Pricing{
				ModelName:   "shared-model",
				Description: "model description",
				TokenPrices: &types.TokenPrices{Input: 4, Output: 8},
				EnableGroup: tt.groups,
			}
			pricing := []model.Pricing{original}
			got := filterPricingByUsableGroups(pricing, tt.usable)
			if len(tt.want) == 0 {
				require.Empty(t, got)
			} else {
				expected := original
				expected.EnableGroup = tt.want
				require.Equal(t, []model.Pricing{expected}, got)
			}
			require.Equal(t, []model.Pricing{original}, pricing)
		})
	}

	require.Nil(t, filterPricingByUsableGroups(nil, map[string]string{"enabled": ""}))
	require.Equal(t, []model.Pricing{}, filterPricingByUsableGroups([]model.Pricing{}, nil))
}

func TestFilterPricingByUsableGroupsPreservesSharedCache(t *testing.T) {
	pricing := []model.Pricing{
		{ModelName: "shared", EnableGroup: []string{"hidden", "group-a", "group-b"}},
		{ModelName: "only-b", EnableGroup: []string{"group-b"}},
	}

	forUserA := filterPricingByUsableGroups(pricing, map[string]string{"group-a": ""})
	require.Equal(t, []model.Pricing{
		{ModelName: "shared", EnableGroup: []string{"group-a"}},
	}, forUserA)

	// The response must not share a writable group slice with the global cache.
	forUserA[0].EnableGroup[0] = "changed-in-response"
	require.Equal(t, []string{"hidden", "group-a", "group-b"}, pricing[0].EnableGroup)

	forUserB := filterPricingByUsableGroups(pricing, map[string]string{"group-b": ""})
	require.Equal(t, []model.Pricing{
		{ModelName: "shared", EnableGroup: []string{"group-b"}},
		{ModelName: "only-b", EnableGroup: []string{"group-b"}},
	}, forUserB)
}

func TestGetPricingUsesConcreteMemberPrices(t *testing.T) {
	db := setupModelGroupCombinationControllerTest(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() {
		common.RedisEnabled = oldRedis
		model.InvalidatePricingCache()
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Model{}, &model.Vendor{}, &model.User{}))
	user := model.User{Username: "pricing-combo", Group: "vip"}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create([]model.Ability{
		{Group: "overlay", Model: "own-model", ChannelId: 4, Enabled: true},
		{Group: "overlay", Model: "no-route", ChannelId: 4, Enabled: true},
		{Group: "offline", Model: "shared-model", ChannelId: 5, Enabled: false},
	}).Error)
	cfg := ratio_setting.GetGroupRatioSetting()
	for _, opt := range []struct {
		old, value string
		update     func(string) error
	}{
		{setting.UserUsableGroups2JSONString(), `{"combo":"Combo","overlay":"Overlay","group-a":"A"}`, setting.UpdateUserUsableGroupsByJSONString},
		{ratio_setting.GroupRatio2JSONString(), `{"combo":99,"group-a":2,"group-b":4,"overlay":3,"offline":0,"vip":1}`, ratio_setting.UpdateGroupRatioByJSONString},
		{ratio_setting.GroupTypes2JSONString(), `{"vip":"user"}`, ratio_setting.UpdateGroupTypesByJSONString},
		{ratio_setting.GroupGroupRatio2JSONString(), `{"vip":{"group-a":0.5,"group-b":0.75}}`, ratio_setting.UpdateGroupGroupRatioByJSONString},
		{ratio_setting.GroupCombinations2JSONString(), `{
			"combo":[{"group":"offline","models":["shared-model"]},{"group":"group-b","models":["shared-model"]},{"group":"group-a","models":["shared-model","gpt-5.6"]}],
			"overlay":[{"group":"overlay","models":["shared-model"]},{"group":"group-a","models":["shared-model","no-route"]}]
		}`, ratio_setting.UpdateGroupCombinationsByJSONString},
		{cfg.SubscriptionModelRatios.MarshalJSONString(), `{"combo":{"shared-model":99},"group-a":{"shared-model":3},"group-b":{"shared-model":0},"overlay":{"own-model":2}}`, func(s string) error { return common.UnmarshalJsonStr(s, cfg.SubscriptionModelRatios) }},
	} {
		t.Cleanup(func() { require.NoError(t, opt.update(opt.old)) })
		require.NoError(t, opt.update(opt.value))
	}
	oldTimed, err := common.Marshal(cfg.GroupTimedRatios)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, common.Unmarshal(oldTimed, cfg.GroupTimedRatios)) })
	require.NoError(t, common.UnmarshalJsonStr(`{"group-b":[{"enabled":true,"ratio":0.25,"kind":"daily","start":"00:00","end":"24:00"}]}`, cfg.GroupTimedRatios))
	model.RefreshPricing()

	for _, tc := range []struct {
		id              int
		ratio, original float64
	}{{user.Id, 0.5, 0.75}, {0, 2, 4}} {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/pricing", nil)
		if tc.id != 0 {
			ctx.Set("id", tc.id)
		}
		GetPricing(ctx)
		var result struct {
			Data []model.Pricing `json:"data"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &result))
		require.NotContains(t, recorder.Body.String(), "group-b")
		byName := make(map[string]model.Pricing)
		for _, item := range result.Data {
			byName[item.ModelName] = item
		}
		require.NotContains(t, byName, "no-route")
		shared := byName["shared-model"]
		require.ElementsMatch(t, []string{"combo", "group-a", "overlay"}, shared.EnableGroup)
		require.Equal(t, map[string]float64{"group-a": 3}, shared.SubscriptionModelRatios)
		members := shared.CombinationPrices["combo"]
		require.Len(t, members, 2)
		require.Equal(t, 0.25, members[0].Ratio)
		require.NotNil(t, members[0].TimedRatio)
		require.Equal(t, tc.original, members[0].TimedRatio.OriginalRatio)
		require.NotNil(t, members[0].SubscriptionModelRatio)
		require.Zero(t, *members[0].SubscriptionModelRatio)
		require.Equal(t, "group-a", members[1].Group)
		require.Equal(t, tc.ratio, members[1].Ratio)
		require.Equal(t, 3.0, *members[1].SubscriptionModelRatio)
		require.Equal(t, members[1:], shared.CombinationPrices["overlay"])
		require.Equal(t, []model.PricingMember{{Group: "group-a", Ratio: tc.ratio}}, byName["gpt-5.6"].CombinationPrices["combo"])
		own := byName["own-model"].CombinationPrices["overlay"]
		require.Len(t, own, 1)
		require.Equal(t, 3.0, own[0].Ratio)
		require.Equal(t, 2.0, *own[0].SubscriptionModelRatio)
	}
	for _, cached := range model.GetPricing() {
		require.Nil(t, cached.CombinationPrices)
		require.Nil(t, cached.SubscriptionModelRatios)
	}
}
