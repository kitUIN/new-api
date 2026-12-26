package router

import (
	"bytes"
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	parallelClients = 8
	parallelTurns   = 3
)

func TestResponsesWebSocketParallelTurns(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wsClients int
	}{{"WS", parallelClients}, {"SSE", 0}, {"mixed", parallelClients / 2}} {
		t.Run(tc.name, func(t *testing.T) {
			testParallelResponses(t, tc.wsClients)
		})
	}
}

func testParallelResponses(t *testing.T, wsClients int) {
	const quota = 10_000_000
	setupRelayRouterTestDB(t)
	db := model.DB
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.BillingOperation{}, &model.UsageJournal{}, &model.Log{}, &model.RelaySession{}, &model.PerfMetricBucket{}))
	oldRatios := ratio_setting.TokenPricesSnapshot()
	t.Cleanup(func() { ratio_setting.PublishTokenPrices(oldRatios) })
	ratio_setting.PublishTokenPrices(ratio_setting.TokenCatalog{"gpt-4o": {Input: 2, Output: 8}})
	user := model.User{
		Username: "parallel", Status: common.UserStatusEnabled, Group: "default", Quota: quota,
		ConcurrencyLimit: common.GetPointer(parallelClients), Setting: `{"billing_preference":"wallet_only","quota_warning_threshold":-1}`,
	}
	require.NoError(t, db.Create(&user).Error)
	key := model.Token{UserId: user.Id, Key: "paralleltestkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: quota}
	require.NoError(t, db.Create(&key).Error)

	var sockets atomic.Int32
	upstream := parallelResponsesUpstream(t, &sockets)
	ch := model.Channel{
		Type: constant.ChannelTypeOpenAI, Name: "parallel", Key: "upstream-key", Group: "default", Models: "gpt-4o",
		Status: common.ChannelStatusEnabled, BaseURL: &upstream.URL,
		OtherSettings: `{"supports_responses_websocket":true,"use_responses_websocket":true,"reuse_responses_websocket":true}`,
	}
	require.NoError(t, db.Create(&ch).Error)
	require.NoError(t, db.Create(&model.Ability{ChannelId: ch.Id, Group: "default", Model: "gpt-4o", Enabled: true}).Error)
	engine := gin.New()
	engine.Use(middleware.RequestId())
	SetRelayRouter(engine)
	gateway := parallelResponsesServer(t, engine)
	endpoint := gateway.URL + "/v1/responses"
	client := gateway.Client()
	client.Timeout = 15 * time.Second
	var wg sync.WaitGroup
	for i := range parallelClients {
		wg.Go(func() {
			runResponsesThread(t, client, endpoint, key.Key, i, i < wsClients)
		})
	}
	wg.Wait()
	require.EqualValues(t, parallelClients, sockets.Load())

	var logs []model.Log
	require.NoError(t, db.Find(&logs).Error)
	require.Len(t, logs, parallelClients*parallelTurns)
	var charged money.USD
	var deltas, wsRounds int
	for _, log := range logs {
		require.Equal(t, "completed", log.Status, log.Content)
		require.Equal(t, model.LogTypeConsume, log.Type)
		require.Equal(t, 20, log.PromptTokens)
		require.Equal(t, 3, log.CompletionTokens)
		other := gjson.Parse(log.Other)
		if other.Get("ws").Bool() {
			wsRounds++
		} else {
			require.True(t, other.Get("upstream_ws").Bool())
		}
		if other.Get("upstream_request_body.ws_delta").Bool() {
			require.True(t, other.Get("upstream_request_body.ws_reused").Bool())
			require.True(t, other.Get("upstream_request_body.ws_preflight_ms").Exists())
			require.Positive(t, other.Get("upstream_request_body.ws_input_saved_bytes").Int())
			deltas++
		}
		charged += log.Quota
	}
	require.Equal(t, wsClients*parallelTurns, wsRounds)
	require.Equal(t, (parallelClients-wsClients)*(parallelTurns-1), deltas)
	require.Positive(t, charged)
	require.NoError(t, db.First(&user, user.Id).Error)
	require.NoError(t, db.First(&key, key.Id).Error)
	require.Equal(t, quota-charged, user.Quota)
	require.Equal(t, quota-charged, key.RemainQuota)
}

// httptest.Server.Close does not wait for hijacked WebSocket handlers. Drain
// those too before setupRelayRouterTestDB restores the shared DB handles.
func parallelResponsesServer(t *testing.T, handler http.Handler) *httptest.Server {
	var handlers sync.WaitGroup
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlers.Add(1)
		defer handlers.Done()
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { server.Close(); handlers.Wait() })
	return server
}

func parallelResponsesUpstream(t *testing.T, sockets *atomic.Int32) *httptest.Server {
	// Don't complete any turn until all eight upstream sockets have a generation in flight.
	var arrived [parallelTurns]atomic.Int32
	var gates [parallelTurns]chan struct{}
	for i := range gates {
		gates[i] = make(chan struct{})
	}
	return parallelResponsesServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if !assert.NoError(t, err) {
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
		sockets.Add(1)
		thread := r.Header.Get("Thread-Id")
		assert.NotEmpty(t, thread)
		native := strings.HasPrefix(thread, "ws-")
		for turn := range parallelTurns {
			_, data, err := conn.ReadMessage()
			if !assert.NoError(t, err) {
				return
			}
			frame := gjson.ParseBytes(data)
			assert.Equal(t, "response.create", frame.Get("type").Str)
			assert.Equal(t, "shared-cache", frame.Get("prompt_cache_key").Str)
			if thread == fmt.Sprintf("sse-%d", parallelClients-1) {
				meta := gjson.Parse(frame.Get("client_metadata.x-codex-turn-metadata").Str)
				assert.Equal(t, thread, meta.Get("thread_id").Str)
				assert.Equal(t, fmt.Sprintf("turn-%d", turn), meta.Get("turn_id").Str)
			}
			assert.False(t, frame.Get("stream").Exists())
			parent, items, question := "", 1, "start"
			if turn > 0 {
				question = fmt.Sprintf("next-%s-%d", thread, turn)
				// WS passes the full replay through; only the final WS turn supplies its own ID.
				if native && turn == 1 {
					items = 3
				} else {
					parent = fmt.Sprintf("resp_%s_%d", thread, turn-1)
				}
			}
			assert.Equal(t, parent, frame.Get("previous_response_id").Str)
			assert.Equal(t, items, len(frame.Get("input").Array()))
			assert.Equal(t, question, frame.Get(fmt.Sprintf("input.%d.content", items-1)).Str)
			id := fmt.Sprintf("resp_%s_%d", thread, turn)
			created := fmt.Sprintf(`{"type":"response.created","response":{"id":%q}}`, id)
			if !assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(created))) {
				return
			}
			if arrived[turn].Add(1) == parallelClients {
				close(gates[turn])
			}
			select {
			case <-gates[turn]:
			case <-time.After(10 * time.Second):
				t.Errorf("turn %d: only %d upstream generations running", turn, arrived[turn].Load())
				return
			}
			delta := fmt.Sprintf(`{"type":"response.output_text.delta","delta":%q}`, "answer-"+question)
			completed := fmt.Sprintf(`{"type":"response.completed","response":{
                "id":%q,"previous_response_id":%q,"status":"completed",
                "output":[{"role":"assistant","type":"message","content":[{"type":"output_text","text":%q}]}],
                "usage":{"input_tokens":20,"output_tokens":3,"total_tokens":23}}}`, id, parent, "answer-"+question)
			for _, event := range []string{delta, completed} {
				if !assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(event))) {
					return
				}
			}
		}
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	}))
}

// The first input and answer are identical across threads. Only the thread
// header distinguishes leases when the shared history is replayed.
func runResponsesThread(t *testing.T, client *http.Client, endpoint, key string, i int, native bool) {
	thread := fmt.Sprintf("sse-%d", i)
	if native {
		thread = fmt.Sprintf("ws-%d", i)
	}
	h := http.Header{
		"Authorization": {"Bearer " + key}, "Content-Type": {"application/json"},
		"Thread-Id": {thread}, "Session-Id": {"shared-session"},
	}
	var ws *websocket.Conn
	if native {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(endpoint, "http"), h)
		if !assert.NoError(t, err) {
			return
		}
		ws = conn
		defer ws.Close()
		defer func() {
			_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		}()
	}
	var history []map[string]string
	for turn := range parallelTurns {
		question := "start"
		if turn > 0 {
			question = fmt.Sprintf("next-%s-%d", thread, turn)
		}
		body := map[string]any{"model": "gpt-4o", "store": false, "prompt_cache_key": "shared-cache"}
		if native {
			body["type"] = "response.create"
			if turn == 2 {
				body["previous_response_id"] = fmt.Sprintf("resp_%s_1", thread)
				history = nil
			}
		} else {
			body["stream"] = true
			if thread == fmt.Sprintf("sse-%d", parallelClients-1) {
				body["client_metadata"] = map[string]string{"x-codex-turn-metadata": fmt.Sprintf(`{"thread_id":%q,"turn_id":"turn-%d"}`, thread, turn)}
			}
		}
		history = append(history, map[string]string{"role": "user", "content": question})
		body["input"] = history
		payload, err := common.Marshal(body)
		if !assert.NoError(t, err) {
			return
		}
		var result string
		if native {
			_ = ws.SetReadDeadline(time.Now().Add(15 * time.Second))
			if !assert.NoError(t, ws.WriteMessage(websocket.TextMessage, payload)) {
				return
			}
			for {
				_, event, err := ws.ReadMessage()
				if !assert.NoError(t, err) {
					return
				}
				result += string(event)
				typ := gjson.GetBytes(event, "type").Str
				if typ == "error" || typ == "response.completed" {
					break
				}
			}
		} else {
			req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
			if !assert.NoError(t, err) {
				return
			}
			req.Header = h.Clone()
			resp, err := client.Do(req)
			if !assert.NoError(t, err) {
				return
			}
			data, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if !assert.NoError(t, err) || !assert.Equal(t, 200, resp.StatusCode, string(data)) {
				return
			}
			assert.Contains(t, resp.Header.Get("Content-Type"), "text/event-stream")
			result = string(data)
			assert.Contains(t, result, `data: {`)
			assert.NotContains(t, result, `"previous_response_id":"resp_`)
		}
		if !assert.Contains(t, result, `"response.completed"`) {
			return
		}
		assert.Contains(t, result, fmt.Sprintf(`"id":"resp_%s_%d"`, thread, turn))
		assert.Contains(t, result, `"delta":"answer-`+question+`"`)
		history = append(history, map[string]string{"role": "assistant", "content": "answer-" + question})
	}
}
