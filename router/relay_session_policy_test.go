package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func setupSessionPolicyTest(t *testing.T, token model.Token) func(string, int, string) {
	t.Helper()
	setupRelaySessionRoutes(t)
	previous := setting.SessionRerouteOnTokenGroupChangeEnabled.Swap(false)
	t.Cleanup(func() { setting.SessionRerouteOnTokenGroupChangeEnabled.Store(previous) })
	require.NoError(t, model.DB.Create(&model.User{Id: 1, Username: "owner", Group: "A", Status: common.UserStatusEnabled}).Error)
	token.Id, token.UserId, token.Key, token.UnlimitedQuota = 1, 1, "policy", true
	require.NoError(t, model.DB.Create(&token).Error)
	engine := gin.New()
	engine.POST("/v1/responses", middleware.BodyStorageCleanup(), middleware.TokenAuth(), middleware.ModelRequestRateLimit(), middleware.Distribute(), func(c *gin.Context) {
		require.NoError(t, service.ClaimRelaySessionRoute(c))
		c.String(http.StatusOK, "%s/%d", c.GetString("group"), c.GetInt("channel_id"))
	})
	return func(key string, status int, expected string) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-test","prompt_cache_key":"`+key+`"}`))
		r.Header.Set("Authorization", "Bearer sk-policy")
		r.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		if status == http.StatusOK {
			require.Equal(t, expected, w.Body.String())
		} else if expected != "" {
			require.Contains(t, w.Body.String(), expected)
		}
	}
}

func TestRelaySessionOpeningHoursAfterKeyEdit(t *testing.T) {
	request := setupSessionPolicyTest(t, model.Token{Group: "A"})
	config := ratio_setting.GetGroupRatioSetting().GroupOpeningHours
	original, err := common.Marshal(config)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, common.Unmarshal(original, config)) })
	closeGroup := func(group string) {
		now := time.Now().In(time.FixedZone("UTC+8", 8*3600))
		data, err := common.Marshal(map[string][]ratio_setting.GroupOpeningInterval{
			group: {{Start: now.Add(time.Hour).Format("15:04"), End: now.Add(2 * time.Hour).Format("15:04")}},
		})
		require.NoError(t, err)
		require.NoError(t, common.Unmarshal(data, config))
	}
	request("existing", 200, "A/1")
	closeGroup("B")
	_, err = model.UpdateTokenGroupByIds(1, 1, "B")
	require.NoError(t, err)
	request("existing", 200, "A/1")
	request("fresh", 403, "group_not_open")
	closeGroup("A")
	request("existing", 403, "group_not_open")
	request("fresh", 200, "B/2")
}

func useSessionPolicyRedis(t *testing.T) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previous, enabled := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	t.Cleanup(func() {
		common.RDB, common.RedisEnabled = previous, enabled
		_ = client.Close()
	})
}

func useSessionGroupRateLimits(t *testing.T, limits string) {
	t.Helper()
	enabled, previous := setting.ModelRequestRateLimitEnabled, setting.ModelRequestRateLimitGroup2JSONString()
	t.Cleanup(func() {
		setting.ModelRequestRateLimitEnabled = enabled
		require.NoError(t, setting.UpdateModelRequestRateLimitGroupByJSONString(previous))
	})
	require.NoError(t, setting.UpdateModelRequestRateLimitGroupByJSONString(limits))
	setting.ModelRequestRateLimitEnabled = true
}

func TestRelaySessionRateLimitAfterKeyEdit(t *testing.T) {
	request := setupSessionPolicyTest(t, model.Token{Group: "A"})
	useSessionPolicyRedis(t)
	useSessionGroupRateLimits(t, `{"A":[0,2],"B":[0,1]}`)
	request("existing", 200, "A/1")
	_, err := model.UpdateTokenGroupByIds(1, 1, "B")
	require.NoError(t, err)
	request("fresh", 429, "")
	request("existing", 200, "A/1")
	request("existing", 429, "")
}

func TestRelaySessionFailoverPoolAfterKeyEdit(t *testing.T) {
	request := setupSessionPolicyTest(t, model.Token{Group: "A", SessionGroupFailoverEnabled: true, SessionFailoverGroups: `["A","pool"]`})
	useSessionPolicyRedis(t)
	old := ratio_setting.GroupCombinations2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(old)) })
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"A":1,"B":2,"pool":3,"C":4}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"A":"A","pool":"pool","C":"C"}`))
	require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(`{"pool":[{"group":"A","models":["other"]},{"group":"B","models":["gpt-test"]}]}`))
	require.NoError(t, model.DB.Where("channel_id = ?", 1).Delete(&model.Ability{}).Error)
	request("existing", 200, "B/2")
	var session model.RelaySession
	require.NoError(t, model.DB.First(&session).Error)
	require.Equal(t, "pool", session.RequestedGroup)
	// Simulate an active lock from before the winning selector was saved.
	require.NoError(t, model.DB.Model(&session).Update("requested_group", "A").Error)
	request("existing", 200, "B/2")
	require.NoError(t, model.DB.First(&session).Error)
	require.Equal(t, "pool", session.RequestedGroup)
	token, err := model.GetTokenByIds(1, 1)
	require.NoError(t, err)
	token.Group, token.SessionGroupFailoverEnabled, token.SessionFailoverGroups = "C", false, ""
	require.NoError(t, token.Update())
	request("existing", 200, "B/2")
	// The user may access B only through the original pool.
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"A":"A","C":"C"}`))
	request("existing", 503, "")
}

func TestRelaySessionDoesNotReplaySkippedGroupEdit(t *testing.T) {
	request := setupSessionPolicyTest(t, model.Token{Group: "A"})
	request("existing", 200, "A/1")
	request("untouched", 200, "A/1")
	setting.SessionRerouteOnTokenGroupChangeEnabled.Store(true)
	_, err := model.UpdateTokenGroupByIds(1, 1, "B")
	require.NoError(t, err)
	setting.SessionRerouteOnTokenGroupChangeEnabled.Store(false)
	request("existing", 200, "A/1")
	setting.SessionRerouteOnTokenGroupChangeEnabled.Store(true)
	request("existing", 200, "A/1")
	request("untouched", 200, "B/2")
}

func TestRelaySessionWebSocketGroupLimitAfterFirstFrame(t *testing.T) {
	engine := newLiteRouter(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"response.completed\",\"response\":" + liteResponse + "}\n\n"))
	}, model.Channel{OtherSettings: `{"supports_responses_websocket":false}`})
	original, usable := ratio_setting.GroupRatio2JSONString(), setting.UserUsableGroups2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(original))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(usable))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"B":2}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"default","B":"B"}`))
	useSessionGroupRateLimits(t, `{"default":[0,1000],"B":[0,1]}`)
	resp := litePost(engine, "/v1/responses", `{"model":"gpt-4o","input":"hello","stream":true,"prompt_cache_key":"keep"}`, "")
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	_, err := model.UpdateTokenGroupByIds(1, 1, "B")
	require.NoError(t, err)
	gateway := parallelResponsesServer(t, engine)
	turn := func(key string) gjson.Result {
		t.Helper()
		ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(gateway.URL, "http")+"/v1/responses", http.Header{"Authorization": {"Bearer litetestkey"}})
		require.NoError(t, err)
		defer ws.Close()
		require.NoError(t, ws.SetReadDeadline(time.Now().Add(5*time.Second)))
		require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","model":"gpt-4o","input":"hello","prompt_cache_key":"`+key+`"}`)))
		_, data, err := ws.ReadMessage()
		require.NoError(t, err)
		_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		return gjson.ParseBytes(data)
	}
	require.EqualValues(t, 429, turn("fresh").Get("status").Int())
	require.Equal(t, "response.completed", turn("keep").Get("type").Str)
}
