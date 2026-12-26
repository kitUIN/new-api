package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGroupChannelBindingsAPI(t *testing.T) {
	db := setupUserQuotaTest(t)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ChannelGroup{}, &model.ChannelModel{}, &model.ChannelDetectorState{}, &model.Ability{}))
	cache, ratios := common.MemoryCacheEnabled, ratio_setting.GroupRatio2JSONString()
	t.Cleanup(func() {
		common.MemoryCacheEnabled = cache
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(ratios))
	})
	common.MemoryCacheEnabled = false
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"test":1}`))
	ch := model.Channel{Id: 7, Key: "private-key", Models: "m", Priority: common.GetPointer(int64(6)), Weight: common.GetPointer(uint(30)), ConcurrencyLimit: common.GetPointer(4)}
	require.NoError(t, ch.Insert())
	call := func(handler gin.HandlerFunc, body string) gjson.Result {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		method := http.MethodGet
		if body != "" {
			method = http.MethodPut
		}
		c.Request = httptest.NewRequest(method, "/", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		handler(c)
		require.NotContains(t, w.Body.String(), "private-key")
		return gjson.Parse(w.Body.String())
	}
	require.True(t, call(SetGroupChannels, `{"group":"test","channel_ids":[7],"overrides":{"7":{"priority":0,"weight":0,"concurrency_limit":0}}}`).Get("success").Bool())
	options := call(GetGroupChannelOptions, "").Get("data.0")
	require.Equal(t, "6", options.Get("priority").Raw)
	require.Equal(t, "30", options.Get("weight").Raw)
	require.Equal(t, "4", options.Get("concurrency_limit").Raw)
	for _, body := range []string{
		`{"group":"test","channel_ids":[7],"overrides":{"7":{"weight":-1}}}`,
		`{"group":"test","channel_ids":[7],"overrides":{"7":{"priority":0.5}}}`,
	} {
		require.False(t, call(SetGroupChannels, body).Get("success").Bool())
	}
	bound := call(GetChannelGroupBindings, "").Get("data.test.0.overrides")
	require.JSONEq(t, `{"priority":0,"weight":0}`, bound.Raw)
	require.True(t, call(SetGroupChannels, `{"group":"test","channel_ids":[7],"overrides":{"7":{}}}`).Get("success").Bool())
	require.Equal(t, "{}", call(GetChannelGroupBindings, "").Get("data.test.0.overrides").Raw)
}

func TestCopyChannelStartsUnbound(t *testing.T) {
	db := setupUserQuotaTest(t)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ChannelGroup{}, &model.ChannelModel{}, &model.ChannelDetectorState{}, &model.Ability{}, &model.ChannelProvider{}))
	cache := common.MemoryCacheEnabled
	t.Cleanup(func() { common.MemoryCacheEnabled = cache })
	common.MemoryCacheEnabled = false
	original := model.Channel{
		Id: 7, Name: "origin", Key: "private-key", Models: "m", Group: "default,flash",
		ConcurrencyLimit: common.GetPointer(3),
		GroupOverrides:   model.GroupChannelOverrides{"flash": {Weight: common.GetPointer(uint(1))}},
	}
	require.NoError(t, original.Insert())
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: "7"}}
	c.Request = httptest.NewRequest(http.MethodPost, "/api/channel/copy/7?suffix=_copy", nil)
	CopyChannel(c)
	require.NotContains(t, w.Body.String(), original.Key)
	response := gjson.Parse(w.Body.String())
	require.True(t, response.Get("success").Bool(), w.Body.String())
	id := int(response.Get("data.id").Int())
	require.Positive(t, id)
	clone, err := model.GetChannelById(id, true)
	require.NoError(t, err)
	require.Equal(t, "origin_copy", clone.Name)
	require.Equal(t, original.Key, clone.Key)
	require.Equal(t, original.ConcurrencyLimit, clone.ConcurrencyLimit)
	require.Empty(t, clone.Group)
	require.Empty(t, clone.GroupOverrides)
	var abilities []model.Ability
	require.NoError(t, db.Find(&abilities).Error)
	require.Len(t, abilities, 2)
	for _, ability := range abilities {
		require.Equal(t, original.Id, ability.ChannelId)
	}
	source, err := model.GetChannelById(original.Id, false)
	require.NoError(t, err)
	require.Equal(t, original.Group, source.Group)
	require.Equal(t, original.GroupOverrides, source.GroupOverrides)
}
