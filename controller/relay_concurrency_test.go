package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestUserListGroupAndConcurrency(t *testing.T) {
	db := setupUserQuotaTest(t)
	oldPolicy := setting.RelayConcurrencyJSON()
	t.Cleanup(func() { _ = setting.UpdateRelayConcurrency(oldPolicy) })
	require.NoError(t, setting.UpdateRelayConcurrency(`{"user_default":6,"users":{"2":0}}`))
	users := []model.User{
		{Id: 1, Username: "member", AffCode: "a", Group: "vip", ConcurrencyLimit: common.GetPointer(0)},
		{Id: 2, Username: "member2", AffCode: "b", Group: "vip", ConcurrencyLimit: common.GetPointer(-1)},
		{Id: 3, Username: "member3", AffCode: "c", Group: "vip-plus"},
	}
	require.NoError(t, db.Create(&users).Error)
	get := func(handler gin.HandlerFunc, path string) gjson.Result {
		t.Helper()
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		handler(c)
		response := gjson.Parse(recorder.Body.String())
		require.True(t, response.Get("success").Bool(), recorder.Body.String())
		return response.Get("data")
	}
	all := get(GetAllUsers, "/")
	require.Equal(t, "null", all.Get("items.0.concurrency_limit").Raw)
	require.Equal(t, "6", all.Get("items.0.inherited_concurrency_limit").Raw)
	filtered := get(SearchUsers, "/search?group=vip")
	require.Equal(t, int64(2), filtered.Get("total").Int())
	require.Equal(t, "-1", filtered.Get("items.0.concurrency_limit").Raw)
	require.Equal(t, "0", filtered.Get("items.0.inherited_concurrency_limit").Raw)
	require.Equal(t, "0", filtered.Get("items.1.concurrency_limit").Raw)
	require.Equal(t, "6", filtered.Get("items.1.inherited_concurrency_limit").Raw)
	require.Zero(t, get(SearchUsers, "/search?group=vip&keyword=3").Get("total").Int())
	require.Equal(t, int64(2), get(SearchUsers, "/search?group=vip&keyword=member&page_size=1").Get("total").Int())
}

func TestGetSelfEffectiveConcurrencyLimit(t *testing.T) {
	db := setupUserQuotaTest(t)
	oldPolicy := setting.RelayConcurrencyJSON()
	t.Cleanup(func() { _ = setting.UpdateRelayConcurrency(oldPolicy) })
	require.NoError(t, setting.UpdateRelayConcurrency(`{"user_default":6,"users":{"2":8,"3":9,"4":10}}`))

	for _, tc := range []struct {
		id       int
		override *int
		want     int
	}{
		{1, nil, 6},
		{2, common.GetPointer(-1), 8},
		{3, common.GetPointer(0), 0},
		{4, common.GetPointer(2), 2},
	} {
		name := "member" + strconv.Itoa(tc.id)
		user := model.User{Id: tc.id, Username: name, AffCode: name, ConcurrencyLimit: tc.override}
		require.NoError(t, db.Create(&user).Error)

		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/user/self", nil)
		c.Set("id", tc.id)
		c.Set("role", common.RoleCommonUser)
		GetSelf(c)
		require.Equal(t, strconv.Itoa(tc.want), gjson.Get(recorder.Body.String(), "data.concurrency_limit").Raw, name)
	}
}

func TestRelayConcurrencyAdminOverrides(t *testing.T) {
	db := setupUserQuotaTest(t)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ChannelProvider{}, &model.ChannelGroup{}, &model.ChannelModel{}, &model.ChannelDetectorState{}, &model.Ability{}))
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	oldRedis, oldGift, oldCache := common.RDB, common.QuotaForNewUser, common.MemoryCacheEnabled
	t.Cleanup(func() {
		common.RDB, common.QuotaForNewUser, common.MemoryCacheEnabled = oldRedis, oldGift, oldCache
		_ = client.Close()
	})
	common.RDB, common.QuotaForNewUser, common.MemoryCacheEnabled = client, 0, false
	call := func(handler gin.HandlerFunc, body string, role int) bool {
		t.Helper()
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("id", 1)
		c.Set("role", role)
		handler(c)
		return gjson.Get(recorder.Body.String(), "success").Bool()
	}
	require.True(t, call(CreateUser, `{"username":"requester","password":"test-password","role":1,"concurrency_limit":3}`, common.RoleAdminUser))
	u, err := model.GetUserById(1, false)
	require.NoError(t, err)
	require.Equal(t, 3, *u.ConcurrencyLimit)
	require.True(t, call(UpdateSelf, `{"username":"requester","original_password":"test-password","concurrency_limit":0}`, common.RoleCommonUser))
	require.False(t, call(UpdateUser, `{"id":1,"username":"requester","concurrency_limit":-2}`, common.RoleAdminUser))
	require.True(t, call(UpdateUser, `{"id":1,"username":"requester"}`, common.RoleAdminUser))
	u, err = model.GetUserById(1, false)
	require.NoError(t, err)
	require.Equal(t, 3, *u.ConcurrencyLimit)
	common.RedisEnabled = true
	for _, n := range []int{0, 6, -1} {
		require.True(t, call(UpdateUser, `{"id":1,"username":"requester","concurrency_limit":`+strconv.Itoa(n)+`}`, common.RoleAdminUser))
		cached, err := model.GetUserCache(1)
		require.NoError(t, err)
		require.Equal(t, n, *cached.ConcurrencyLimit)
	}
	common.RedisEnabled = false
	provider := model.ChannelProvider{Name: "provider", BaseURL: "https://provider.example"}
	require.NoError(t, db.Create(&provider).Error)
	require.True(t, call(AddChannel, `{"mode":"single","channel":{"provider_id":1,"type":1,"name":"test","key":"key","models":"test-model","concurrency_limit":2,"settings":"{\"hide_group_concurrency\":true}"}}`, common.RoleAdminUser))
	require.False(t, call(UpdateChannel, `{"id":1,"concurrency_limit":100000001}`, common.RoleAdminUser))
	require.True(t, call(UpdateChannel, `{"id":1,"name":"updated"}`, common.RoleAdminUser))
	ch, err := model.GetChannelById(1, true)
	require.NoError(t, err)
	require.Equal(t, 2, *ch.ConcurrencyLimit)
	require.True(t, ch.GetOtherSettings().HideGroupConcurrency)
	for _, n := range []int{0, 5, -1} {
		require.True(t, call(UpdateChannel, `{"id":1,"concurrency_limit":`+strconv.Itoa(n)+`}`, common.RoleAdminUser))
		ch, err = model.GetChannelById(1, true)
		require.NoError(t, err)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		require.Nil(t, middleware.SetupContextForSelectedChannel(c, ch, "test-model"))
		limit, ok := common.GetContextKeyType[*int](c, constant.ContextKeyChannelConcurrency)
		require.True(t, ok)
		require.Equal(t, n, *limit)
	}
}

func TestRelayConcurrencyHTTPRejection(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	oldRedis, oldEnabled, oldLogs, oldPolicy := common.RDB, common.RedisEnabled, common.LogConsumeEnabled, setting.RelayConcurrencyJSON()
	defer func() {
		common.RDB, common.RedisEnabled, common.LogConsumeEnabled = oldRedis, oldEnabled, oldLogs
		_ = setting.UpdateRelayConcurrency(oldPolicy)
	}()
	common.RDB, common.RedisEnabled, common.LogConsumeEnabled = client, true, false
	require.NoError(t, setting.UpdateRelayConcurrency(`{"queue_limit":1,"users":{"42":9},"groups":{"member":1},"channels":{"7":10}}`))
	setOverrides := func(c *gin.Context, uid int) {
		common.SetContextKey(c, constant.ContextKeyUserId, uid)
		common.SetContextKey(c, constant.ContextKeyChannelId, 7)
		common.SetContextKey(c, constant.ContextKeyChannelConcurrency, common.GetPointer(1))
		if uid == 42 {
			(&model.UserBase{ConcurrencyLimit: common.GetPointer(1)}).WriteContext(c)
		}
	}
	first, _ := gin.CreateTestContext(httptest.NewRecorder())
	first.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	setOverrides(first, 42)
	info := &relaycommon.RelayInfo{UserId: 42, TokenId: 1, UsingGroup: "member", StartTime: time.Now()}
	require.Nil(t, model.BeginRequestLog(first, info, nil))
	defer model.FinishRequestLog(first, info, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	second, _ := gin.CreateTestContext(httptest.NewRecorder())
	second.Request = httptest.NewRequest("POST", "/v1/responses", nil).WithContext(ctx)
	setOverrides(second, 42)
	wait := &relaycommon.RelayInfo{UserId: 42, TokenId: 2, UsingGroup: "member", StartTime: time.Now()}
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := model.BeginRequestLog(second, wait, nil)
		model.FinishRequestLog(second, wait, err)
	}()
	defer func() { cancel(); <-done }()
	require.Eventually(t, func() bool { return client.ZCard(ctx, "new-api:{relay}:user:42:wait").Val() == 1 }, time.Second, 10*time.Millisecond)
	for _, tc := range []struct {
		uid            int
		group, message string
	}{
		{42, "member", "“member”分组并发达到限制上限1/1"},
		{42, "other", "用户并发限制达到上限1/1"},
		{43, "other", "渠道并发限制达到上限1/1"},
	} {
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"unpriced-model","messages":[{"role":"user","content":"test"}]}`)).WithContext(ctx)
		c.Request.Header.Set("Content-Type", "application/json")
		setOverrides(c, tc.uid)
		common.SetContextKey(c, constant.ContextKeyTokenId, 3)
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "combination")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, tc.group)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, "unpriced-model")
		c.Set(common.RequestIdKey, "local-limit")
		Relay(c, types.RelayFormatOpenAI)
		require.Equal(t, 429, response.Code)
		require.Equal(t, tc.message, gjson.Get(response.Body.String(), "error.message").String())
		require.Empty(t, c.GetStringSlice("use_channel"))
	}
}

func TestCombinationOverflowBindsSessionBeforeUpstream(t *testing.T) {
	testGroupOverflowBindsSessionBeforeUpstream(t, "pool")
}

func TestFixedGroupOverflowBindsSessionBeforeUpstream(t *testing.T) {
	testGroupOverflowBindsSessionBeforeUpstream(t, "fixed")
}

func testGroupOverflowBindsSessionBeforeUpstream(t *testing.T, root string) {
	require.NoError(t, i18n.Init())
	db := setupUserQuotaTest(t)
	require.NoError(t, db.AutoMigrate(&model.RelaySession{}, &model.Channel{}, &model.ChannelGroup{}, &model.ChannelModel{}, &model.ChannelDetectorState{}, &model.Ability{}))
	oldPolicy, oldCombinations := setting.RelayConcurrencyJSON(), ratio_setting.GroupCombinations2JSONString()
	oldCache, oldLogs := common.MemoryCacheEnabled, common.LogConsumeEnabled
	oldMode := setting.GroupOverflowAtCapacityEnabled.Swap(true)
	t.Cleanup(func() {
		setting.GroupOverflowAtCapacityEnabled.Store(oldMode)
		common.MemoryCacheEnabled, common.LogConsumeEnabled = oldCache, oldLogs
		require.NoError(t, setting.UpdateRelayConcurrency(oldPolicy))
		require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(oldCombinations))
	})
	common.MemoryCacheEnabled, common.LogConsumeEnabled = false, true
	require.NoError(t, setting.UpdateRelayConcurrency(`{"user_default":0,"channel_default":1,"queue_limit":1}`))
	require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(`{"pool":[{"group":"A","models":["m"]},{"group":"B","models":["m"]},{"group":"C","models":["m"]}]}`))
	for i, group := range []string{"A", "B", "C"} {
		ch := &model.Channel{Id: i + 1, Group: group, Key: "key-" + group, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Models: "m"}
		if root == "fixed" {
			ch.Group, ch.Priority = root, common.GetPointer(int64(3-i))
		}
		require.NoError(t, db.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
	}
	engine := gin.New()
	engine.POST("/v1/responses", middleware.BodyStorageCleanup(), func(c *gin.Context) {
		c.Set("id", 10)
		c.Set("token_id", 11)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, root)
		common.SetContextKey(c, constant.ContextKeyTokenGroup, root)
		if id := c.GetHeader("Test-Channel"); id != "" {
			common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, id)
		}
		c.Next()
	}, middleware.Distribute(), func(c *gin.Context) {
		var request dto.OpenAIResponsesRequest
		require.NoError(t, common.UnmarshalBodyReusable(c, &request))
		info, err := relaycommon.GenRelayInfo(c, types.RelayFormatOpenAIResponses, &request, nil)
		require.NoError(t, err)
		apiErr := beginRoutedRelayLog(c, info)
		defer model.FinishRequestLog(c, info, apiErr)
		if apiErr != nil {
			c.String(apiErr.StatusCode, "%s", apiErr.Error())
			return
		}
		require.Equal(t, root, info.TokenGroup)
		require.Equal(t, info.UsingGroup, c.GetString("group"))
		if c.GetHeader("X-Session-ID") != "" {
			upstream := types.NewErrorWithStatusCode(errors.New("upstream request failed"), types.ErrorCodeBadResponse, 502)
			require.False(t, service.NewRelayAttempts(c, info).Failed(info, c.GetInt("channel_id"), upstream))
			require.False(t, service.PrepareGroupCombinationFailover(c, &service.RetryParam{Ctx: c, TokenGroup: root, ModelName: "m"}))
		}
		key := common.GetContextKeyString(c, constant.ContextKeyChannelKey)
		if root == "fixed" {
			require.Equal(t, root, info.UsingGroup)
		} else {
			require.Equal(t, "key-"+info.UsingGroup, key)
		}
		c.String(200, "%s", key)
	})
	request := func(session string, status int, expected string) {
		t.Helper()
		w := httptest.NewRecorder()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		body := `{"model":"m","input":"hello"}`
		if session == "history" {
			body = `{"model":"m","input":"hello","previous_response_id":"resp_1"}`
		}
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		switch session {
		case "specified":
			req.Header.Set("Test-Channel", "1")
		case "history": // Explicit continuation without a session ID.
		default:
			req.Header.Set("X-Session-ID", session)
		}
		engine.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		if expected != "" {
			require.Equal(t, expected, w.Body.String())
		}
	}
	occupy := func(id int) func() {
		t.Helper()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
		info := &relaycommon.RelayInfo{UserId: 55, StartTime: time.Now()}
		slot, e := model.ReserveRelayRoute(c, info, "outside", id, nil, false)
		require.Nil(t, e)
		require.True(t, slot.Accepted)
		release := func() { model.FinishRequestLog(c, info, nil) }
		t.Cleanup(release)
		return release
	}
	releaseA := occupy(1)
	request("sticky", 200, "key-B")
	var log model.Log
	require.NoError(t, db.Where("user_id = ?", 10).First(&log).Error)
	if root == "fixed" {
		require.Equal(t, root, log.Group)
	} else {
		require.Equal(t, "B", log.Group)
	}
	require.Equal(t, 2, log.ChannelId)
	require.Contains(t, log.Other, `"overflow"`)
	releaseWaiter := occupy(1)
	request("history", 429, "")
	request("specified", 429, "")
	releaseWaiter()
	releaseA()
	request("sticky", 200, "key-B")
	releaseB := occupy(2)
	releaseBWaiter := occupy(2)
	request("sticky", 429, "") // A and C are idle, but this session must stay on B.
	request("fresh", 200, "key-A")

	releaseBWaiter()
	releaseB()
	// Neither a disabled ability nor a disabled channel can move a lock.
	require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ?", 2).Update("enabled", false).Error)
	request("sticky", 503, "")
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 2).Update("status", common.ChannelStatusManuallyDisabled).Error)
	request("sticky", 503, "")
	require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ?", 2).Update("enabled", true).Error)
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 2).Update("status", common.ChannelStatusAutoDisabled).Error)
	request("sticky", 503, "")
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 2).Update("status", common.ChannelStatusEnabled).Error)
	request("sticky", 200, "key-B")
}
