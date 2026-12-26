package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestChannelDegradationAPI(t *testing.T) {
	setupChannelTestDB(t)
	service.InitHttpClient()
	var mu sync.Mutex
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string `json:"model"`
			Stream   *bool  `json:"stream"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := common.DecodeJson(r.Body, &req); err != nil || len(req.Messages) != 1 || req.Stream == nil {
			t.Errorf("invalid request, err=%v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		prompt := req.Messages[0].Content
		mu.Lock()
		calls = append(calls, fmt.Sprintf("%s %s %t %s", r.Header.Get("Authorization"), req.Model, *req.Stream, prompt))
		mu.Unlock()
		if !*req.Stream {
			answer := "大狗叫！"
			if prompt == "ciallo" {
				answer = "private reply: Ciallo"
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":"%s","reasoning_content":"(∠・ω< )"}}],"usage":{"prompt_tokens":5,"completion_tokens":3,"total_tokens":8}}`, answer)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		parts := []string{"大狗", "叫！"}
		if prompt == "ciallo" {
			parts = []string{"(∠・ω<", " )⌒☆"}
		}
		for _, part := range parts {
			fmt.Fprintf(w, "data: "+`{"id":"test","model":"target","choices":[{"index":0,"delta":{"content":"%s"}}]}`+"\n\n", part)
		}
		fmt.Fprint(w, "data: "+`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":3,"total_tokens":8}}`+"\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	ch := &model.Channel{
		Id: 1, Type: constant.ChannelTypeOpenRouter, Key: "off\nactive", BaseURL: &server.URL,
		Models: "alias,other", ModelMapping: common.GetPointer(`{"alias":"target"}`),
		ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyStatusList: map[int]int{0: common.ChannelStatusManuallyDisabled}},
	}
	require.NoError(t, model.DB.Create(ch).Error)
	router := gin.New()
	router.POST("/:id/test", TestChannelDegradation)
	router.PUT("/:id/schedule", UpdateChannelDegradationSchedule)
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
	load := func() model.ChannelDegradation {
		stored, err := model.GetChannelById(ch.Id, false)
		require.NoError(t, err)
		require.Zero(t, stored.Fingerprint)
		return stored.Degradation
	}
	require.False(t, call("POST", "/1/test", `{"model":"unknown"}`))
	require.False(t, call("PUT", "/1/schedule", `{"model":"alias"}`))
	require.False(t, call("PUT", "/1/schedule", `{"model":"unknown","interval_minutes":10}`))
	require.True(t, call("PUT", "/1/schedule", `{"model":"target","interval_minutes":10}`))
	plan := load()
	require.True(t, plan.IsStream())
	require.Equal(t, "target", plan.ModelName)
	require.True(t, call("POST", "/1/test", `{"model":"other","stream":false}`))
	require.Eventually(t, func() bool {
		stored, err := model.GetChannelById(ch.Id, false)
		return err == nil && stored.Degradation.ManualResult != nil
	}, 5*time.Second, 10*time.Millisecond)
	manual := load()
	require.Zero(t, manual.LeaseUntil)
	require.Equal(t, plan.NextCheckAt, manual.NextCheckAt)
	require.Equal(t, "mismatch", manual.ManualResult.Decision)
	require.Equal(t, "other", manual.ManualResult.Model)
	require.Len(t, manual.ManualResult.Checks, 2)
	require.Equal(t, "private reply: Ciallo", manual.ManualResult.Checks[1].Reply)
	require.Nil(t, manual.ScheduledResult)
	require.Empty(t, degradationAlert(ch, false, *manual.ManualResult))
	alert := degradationAlert(ch, true, *manual.ManualResult)
	require.Contains(t, alert, "other")
	require.Contains(t, alert, "ciallo")
	require.NotContains(t, alert, "叮咚鸡")
	require.NotContains(t, alert, "active")
	require.NotContains(t, alert, "private reply")
	require.NotContains(t, alert, "大狗叫")
	runDue := func() {
		require.NoError(t, model.DB.Table("channels").Where("id = ?", ch.Id).Update("degradation_next_run_at", 1).Error)
		require.NoError(t, model.DB.Model(&model.ChannelDetectorState{}).Where("channel_id = ? AND kind = ?", ch.Id, "degradation").Update("next_run_at", 1).Error)
		degradationDetector.testDue()
	}
	runDue()
	scheduled := load()
	require.NotNil(t, scheduled.ScheduledResult)
	require.Equal(t, "passed", scheduled.ScheduledResult.Decision)
	require.Empty(t, degradationAlert(ch, true, *scheduled.ScheduledResult))
	require.Equal(t, "target", scheduled.ScheduledResult.Model)
	require.Equal(t, manual.ManualResult, scheduled.ManualResult)
	require.Greater(t, scheduled.NextCheckAt, common.GetTimestamp())
	require.NoError(t, model.DB.Table("channels").Where("id = ?", ch.Id).Update("model_mapping", "").Error)
	runDue()
	require.Equal(t, "invalid_model", load().ScheduledResult.Decision)
	router.GET("/:id", GetChannel)
	history := func(query string) []model.CheckHistoryItem[model.DegradationResult] {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/1"+query, nil))
		require.Equal(t, 200, w.Code)
		require.NotContains(t, w.Body.String(), "off\\nactive")
		var res struct {
			Success bool          `json:"success"`
			Data    model.Channel `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &res))
		require.True(t, res.Success)
		return res.Data.Degradation.History
	}
	require.Empty(t, history(""))
	require.Empty(t, history("?detector_history=fingerprint"))
	items := history("?detector_history=degradation")
	require.Len(t, items, 3)
	require.False(t, items[0].Scheduled)
	require.Equal(t, *manual.ManualResult, items[0].Result)
	require.True(t, items[1].Scheduled)
	require.Equal(t, *scheduled.ScheduledResult, items[1].Result)
	require.Equal(t, "invalid_model", items[2].Result.Decision)
	require.Greater(t, items[2].ID, items[1].ID)
	require.True(t, call("PUT", "/1/schedule", `{"interval_minutes":0,"stream":false}`))
	require.False(t, load().IsStream())
	require.Zero(t, load().NextCheckAt)
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []string{
		"Bearer active other false 叮咚鸡", "Bearer active other false ciallo",
		"Bearer active target true 叮咚鸡", "Bearer active target true ciallo",
	}, calls)
}
