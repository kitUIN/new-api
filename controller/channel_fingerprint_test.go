package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupChannelTestDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	original, logging, redis := model.DB, common.LogConsumeEnabled, common.RedisEnabled
	model.DB, common.LogConsumeEnabled, common.RedisEnabled = db, false, false
	t.Cleanup(func() {
		model.DB, common.LogConsumeEnabled, common.RedisEnabled = original, logging, redis
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ChannelDetectorState{}, &model.ChannelCheckRecord{}, &model.User{}))
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "admin", Group: "default"}).Error)
}

func TestChannelFingerprintSample(t *testing.T) {
	setupChannelTestDB(t)
	service.InitHttpClient()
	for _, tc := range []struct {
		channelType           int
		path, field, response string
	}{
		{constant.ChannelTypeOpenAI, "/v1/responses", "input", `{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"123 321"}]}],"usage":{"input_tokens":5,"output_tokens":3,"total_tokens":8}}`},
		{constant.ChannelTypeOpenRouter, "/v1/chat/completions", "messages", `{"choices":[{"message":{"role":"assistant","content":"123 321","reasoning_content":"999"}}],"usage":{"prompt_tokens":5,"completion_tokens":3,"total_tokens":8}}`},
	} {
		t.Run(tc.field, func(t *testing.T) {
			var body map[string]any
			var path, auth string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path, auth = r.URL.Path, r.Header.Get("Authorization")
				if err := common.DecodeJson(r.Body, &body); err != nil {
					t.Error(err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.response))
			}))
			ch := &model.Channel{Id: 1, Type: tc.channelType, Key: "test-key", BaseURL: &server.URL, Models: "alias", ModelMapping: common.GetPointer(`{"alias":"target"}`)}
			text, err := fingerprintDetector.sample(context.Background(), ch, "target", "sample prompt", false)
			server.Close()
			require.NoError(t, err)
			require.Equal(t, "123 321", text)
			require.Equal(t, tc.path, path)
			require.Equal(t, "Bearer test-key", auth)
			require.Equal(t, "target", body["model"])
			require.Equal(t, false, body["stream"])
			require.Equal(t, []any{map[string]any{"role": "user", "content": "sample prompt"}}, body[tc.field])
			require.NotContains(t, body, "max_tokens")
		})
	}
}

func TestChannelFingerprintFullStream(t *testing.T) {
	setupChannelTestDB(t)
	service.InitHttpClient()
	const count = 200
	for _, tc := range []struct {
		name        string
		channelType int
		delta, done string
	}{
		{"responses", constant.ChannelTypeOpenAI,
			`{"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"123 "}`,
			`{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":5,"output_tokens":200,"total_tokens":205}}}`},
		{"chat", constant.ChannelTypeOpenRouter,
			`{"id":"chatcmpl_1","model":"target","choices":[{"index":0,"delta":{"content":"123 "}}]}`,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":200,"total_tokens":205}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := strings.Repeat("data: "+tc.delta+"\n\n", count) + "data: " + tc.done + "\n\ndata: [DONE]\n\n"
			require.Greater(t, len(stream), 8<<10)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte(stream))
			}))
			defer server.Close()
			ch := &model.Channel{Id: 1, Type: tc.channelType, Key: "test-key", BaseURL: &server.URL, Models: "target"}
			text, err := fingerprintDetector.sample(t.Context(), ch, "target", "sample", true)
			require.NoError(t, err)
			require.Equal(t, strings.Repeat("123 ", count), text)
		})
	}
}

func TestExtractFingerprintStreamText(t *testing.T) {
	chat, err := extractDetectorStreamText(string(constant.EndpointTypeOpenAI), []byte("data: {\"choices\":[{\"delta\":{\"content\":\"123 \"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"321\"}}]}\n\ndata: [DONE]\n"))
	require.NoError(t, err)
	require.Equal(t, "123 321", chat)

	responses, err := extractDetectorStreamText(string(constant.EndpointTypeOpenAIResponse), []byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"123 \"}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"321\"}\n\ndata: {\"type\":\"response.completed\"}\n"))
	require.NoError(t, err)
	require.Equal(t, "123 321", responses)
}

func TestChannelFingerprintAPI(t *testing.T) {
	setupChannelTestDB(t)
	ch := &model.Channel{Id: 1, Models: "alias", ModelMapping: common.GetPointer(`{"alias":"target"}`)}
	require.NoError(t, model.DB.Create(ch).Error)
	router := gin.New()
	router.POST("/:id/test", TestChannelFingerprint)
	router.PUT("/:id/schedule", UpdateChannelFingerprintSchedule)
	call := func(method, path, body string) bool {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		require.Equal(t, 200, w.Code)
		var result struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
		return result.Success
	}
	require.False(t, call("POST", "/1/test", `{"model":"unknown"}`))
	require.False(t, call("PUT", "/1/schedule", `{"model":"alias"}`))
	require.False(t, call("PUT", "/1/schedule", `{"model":"unlisted","interval_minutes":1}`))
	require.True(t, call("PUT", "/1/schedule", `{"model":"target","interval_minutes":60}`))
	stored, err := model.GetChannelById(1, false)
	require.NoError(t, err)
	require.Equal(t, "target", stored.Fingerprint.Model)
	require.Equal(t, 60, stored.Fingerprint.IntervalMinutes)
	// If the mapping disappears before a scheduled round, record the failure
	// without contacting either the reference bank or the upstream.
	require.NoError(t, model.DB.Table("channels").Where("id = ?", 1).Updates(map[string]any{"model_mapping": "", "fingerprint_next_run_at": 1}).Error)
	require.NoError(t, model.DB.Model(&model.ChannelDetectorState{}).Where("channel_id = ? AND kind = ?", 1, "fingerprint").Update("next_run_at", 1).Error)
	fingerprintDetector.testDue()
	stored, err = model.GetChannelById(1, false)
	require.NoError(t, err)
	require.NotNil(t, stored.Fingerprint.Scheduled)
	require.Equal(t, "invalid_model", stored.Fingerprint.Scheduled.Decision)
	require.Greater(t, stored.Fingerprint.NextRunAt, common.GetTimestamp())
	require.True(t, call("PUT", "/1/schedule", `{"interval_minutes":0}`))
	stored, err = model.GetChannelById(1, false)
	require.NoError(t, err)
	require.Zero(t, stored.Fingerprint.NextRunAt)
}
