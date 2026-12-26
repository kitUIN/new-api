package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupUpstreamUsageDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.UpstreamUsageProvider{}, &model.UpstreamUsageAccount{}, &model.UpstreamWindowSnapshot{}, &model.OpenAIAccount{}))
}

func TestUpstreamUsageMissingRequestsStayAbsent(t *testing.T) {
	for _, raw := range []string{`{"tokens":123}`, `{"tokens":123,"requests":null}`} {
		var stats UpstreamUsageStats
		require.NoError(t, common.UnmarshalJsonStr(raw, &stats))
		encoded, err := common.Marshal(stats)
		require.NoError(t, err)
		require.NotContains(t, string(encoded), `"requests"`)
	}
}

func TestUpstreamUsageRefreshPersistenceAndFailure(t *testing.T) {
	setupUpstreamUsageDB(t)
	refreshes, requests := 0, 0
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/refresh" {
			refreshes++
			require.Equal(t, http.MethodPost, r.Method)
			var body map[string]string
			require.NoError(t, common.DecodeJson(r.Body, &body))
			require.Equal(t, "refresh-secret", body["refresh_token"])
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"new-access-secret","refresh_token":"new-refresh-secret"}}`))
			return
		}
		if r.URL.Path == "/api/v1/admin/accounts" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"id":1},{"id":2}],"total":2,"page":1,"pages":1}}`))
			return
		}
		requests++
		require.Equal(t, "Asia/Shanghai", r.URL.Query().Get("timezone"))
		require.Contains(t, []string{"/api/v1/admin/accounts/1/usage", "/api/v1/admin/accounts/2/usage"}, r.URL.Path)
		if fail {
			w.WriteHeader(503)
			_, _ = w.Write([]byte("sensitive upstream body"))
			return
		}
		if r.Header.Get("Authorization") != "Bearer new-access-secret" {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"updated_at":"2026-09-28T11:09:17+08:00","five_hour":{"utilization":0,"remaining_seconds":0,"window_stats":{"requests":0}},"seven_day":{"utilization":30,"window_stats":{"requests":3998,"tokens":466280056,"cost":451.41,"standard_cost":451.41,"cost_without_long_context":200,"user_cost":63.19}}}}`))
	}))
	defer server.Close()
	input := model.UpstreamUsageProviderInput{BaseURL: server.URL, AccessToken: "old-access-secret", RefreshToken: "refresh-secret", IntervalMinutes: 5}
	id, err := SaveUpstreamUsage(0, input)
	require.NoError(t, err)
	// A previously manually configured account must retain its local ID and bindings.
	legacy := model.UpstreamUsageAccount{ProviderID: id, AccountID: 1, GroupsJSON: `["group-a"]`}
	require.NoError(t, model.DB.Create(&legacy).Error)
	require.NoError(t, PollUpstreamUsage(context.Background(), id, true))
	require.Equal(t, 1, refreshes)
	require.Equal(t, 3, requests)
	require.NoError(t, PollUpstreamUsage(context.Background(), id, true))
	require.Equal(t, 3, requests, "not yet due")
	saved, err := model.GetUpstreamUsageProvider(id)
	require.NoError(t, err)
	require.Equal(t, "new-refresh-secret", saved.RefreshToken)
	views, err := ListUpstreamUsage()
	require.NoError(t, err)
	require.Equal(t, legacy.ID, views[0].Accounts[0].ID)
	require.True(t, views[0].Accounts[0].Available)
	usage := views[0].Accounts[0].Usage
	require.Equal(t, float64(0), *usage.FiveHour.Utilization)
	require.NotNil(t, usage.FiveHour.WindowStats.Requests)
	require.Zero(t, *usage.FiveHour.WindowStats.Requests)
	require.NotNil(t, usage.SevenDay.WindowStats.Requests)
	require.Equal(t, int64(3998), *usage.SevenDay.WindowStats.Requests)
	require.Equal(t, 451.41, usage.SevenDay.WindowStats.Cost)
	require.Nil(t, usage.SevenDay.WindowStats.CostWithoutLongContext)
	require.Equal(t, []string{"group-a"}, views[0].Accounts[0].Groups)
	encoded, err := common.Marshal(views)
	require.NoError(t, err)
	for _, secret := range []string{"access_token", "refresh_token", "secret", "user_cost"} {
		require.NotContains(t, string(encoded), secret)
	}
	// Blank credentials preserve rotated tokens and retained accounts keep their snapshot.
	input.AccessToken, input.RefreshToken = "", ""
	_, err = SaveUpstreamUsage(id, input)
	require.NoError(t, err)
	saved, err = model.GetUpstreamUsageProvider(id)
	require.NoError(t, err)
	require.Equal(t, "new-access-secret", saved.AccessToken)
	views, err = ListUpstreamUsage()
	require.NoError(t, err)
	require.Len(t, views[0].Accounts, 2)
	require.NotNil(t, views[0].Accounts[0].Usage)
	fail = true
	require.NoError(t, PollUpstreamUsage(context.Background(), id, false))
	views, err = ListUpstreamUsage()
	require.NoError(t, err)
	require.False(t, views[0].Accounts[0].Available)
	require.Equal(t, "upstream HTTP 503", views[0].Accounts[0].LastError)
	require.NotNil(t, views[0].Accounts[0].Usage, "retain last successful snapshot")
	require.NoError(t, model.DB.Model(&model.UpstreamUsageAccount{}).Where("provider_id = ?", id).Updates(map[string]interface{}{"last_error": "", "fetched_at": time.Now().Add(-time.Hour).Unix()}).Error)
	views, err = ListUpstreamUsage()
	require.NoError(t, err)
	require.False(t, views[0].Accounts[0].Available, "expired snapshots are unavailable")
	require.NoError(t, DeleteUpstreamUsage(id))
	var count int64
	require.NoError(t, model.DB.Model(&model.UpstreamUsageAccount{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestUpstreamUsageInvalidResponses(t *testing.T) {
	for _, body := range []string{`{}`, `{"code":1,"data":{}}`, `{"code":0,"data":null}`, `{"code":0,"data":{"seven_day":{}}}`, `{"code":0,"data":{"seven_day":{"utilization":101}}}`, `{"code":0,"data":{"seven_day":{"utilization":-1}}}`, `not json`} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
			defer server.Close()
			canRefresh := false
			_, err := fetchUpstreamAccountUsage(context.Background(), &model.UpstreamUsageProvider{BaseURL: server.URL}, 1, &canRefresh)
			require.Error(t, err)
		})
	}
}

func TestUpstreamUsageValidationAndBaseChange(t *testing.T) {
	setupUpstreamUsageDB(t)
	input := model.UpstreamUsageProviderInput{BaseURL: "https://example.com", AccessToken: "access", RefreshToken: "refresh", IntervalMinutes: 1}
	for _, url := range []string{"file:///tmp/foo", "https://user:pass@example.com", "https://example.com?token=secret", "ftp://example.com"} {
		invalid := input
		invalid.BaseURL = url
		require.Error(t, invalid.Validate())
	}
	invalid := input
	invalid.IntervalMinutes = 0
	require.Error(t, invalid.Validate())
	invalid = input
	invalid.Name = strings.Repeat("a", 129)
	require.Error(t, invalid.Validate())
	id, err := SaveUpstreamUsage(0, input)
	require.NoError(t, err)
	require.NoError(t, model.DB.Create(&model.UpstreamUsageAccount{ProviderID: id, AccountID: 1, Email: "old@example.com", GroupsJSON: `["a"]`, UsageJSON: `{"seven_day":{"utilization":0}}`, FetchedAt: time.Now().Unix()}).Error)
	input.BaseURL = "https://new.example.com"
	input.AccessToken = ""
	_, err = SaveUpstreamUsage(id, input)
	require.Error(t, err, "must not reuse credentials for another host")
	input.AccessToken = "new"
	_, err = SaveUpstreamUsage(id, input)
	require.NoError(t, err)
	views, err := ListUpstreamUsage()
	require.NoError(t, err)
	require.Empty(t, views[0].Accounts, "another host must not inherit accounts, bindings or usage")
}

func TestUpstreamUsageDoesNotFollowRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://example.com")
		w.WriteHeader(302)
	}))
	defer server.Close()
	canRefresh := false
	_, err := fetchUpstreamAccountUsage(context.Background(), &model.UpstreamUsageProvider{BaseURL: server.URL}, 1, &canRefresh)
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "302"))
}

func setupWindowLogDB(t *testing.T) *gorm.DB {
	t.Helper()
	logs, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := logs.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldLogDB := model.LOG_DB
	model.LOG_DB = logs
	t.Cleanup(func() { model.LOG_DB = oldLogDB; _ = sqlDB.Close() })
	require.NoError(t, logs.AutoMigrate(&model.Log{}))
	return logs
}

func TestUpstreamWindowHistoryAndFullWindowStats(t *testing.T) {
	setupUpstreamUsageDB(t)
	logs := setupWindowLogDB(t)

	week := `{"window_id":"7d_A","utilization":20,"started_at":"2026-12-01T10:00:00+08:00","resets_at":"2026-12-08T02:00:00Z"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/admin/accounts" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"id":7}],"total":1,"page":1,"pages":1}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"seven_day":` + week + `}}`))
	}))
	defer server.Close()
	id, err := SaveUpstreamUsage(0, model.UpstreamUsageProviderInput{BaseURL: server.URL + "/", AccessToken: "token", RefreshToken: "refresh", IntervalMinutes: 5})
	require.NoError(t, err)
	poll := func() { require.NoError(t, PollUpstreamUsage(context.Background(), id, false)) }
	poll()
	week = `{"window_id":"7d_A","utilization":90,"window_stats":{"requests":42,"tokens":1000,"cost":2}}`
	poll()
	week = `{"window_id":"7d_a","utilization":0,"utilization_unknown":true}`
	poll()
	var count int64
	require.NoError(t, model.DB.Model(&model.UpstreamWindowSnapshot{}).Count(&count).Error)
	require.EqualValues(t, 2, count)
	old := model.NewUpstreamWindow(server.URL, 7, "7d_A")
	current := model.NewUpstreamWindow(server.URL, 7, "7d_a")
	other := model.NewUpstreamWindow(server.URL+"/other", 7, "7d_A")
	otherID := model.NewUpstreamWindow(server.URL, 8, "7d_A")
	require.NoError(t, logs.Create(&[]model.Log{
		{Type: model.LogTypeConsume, UpstreamWindow: old, CreatedAt: 10, Username: "alice", Quota: 3, PromptTokens: 5},
		{Type: model.LogTypeConsume, UpstreamWindow: old, CreatedAt: 20, Username: "alice", Quota: 7, CompletionTokens: 4},
		{Type: model.LogTypeConsume, UpstreamWindow: old, CreatedAt: 21, Username: "bob", Quota: 30},
		{Type: model.LogTypeConsume, UpstreamWindow: current, CreatedAt: 22, Username: "alice"},
		{Type: model.LogTypeConsume, UpstreamWindow: other, CreatedAt: 23, Username: "alice"},
		{Type: model.LogTypeConsume, UpstreamWindow: otherID, CreatedAt: 24, Username: "alice"},
		{Type: model.LogTypeError, UpstreamWindow: current, CreatedAt: 25, Username: "alice"},
		{Type: model.LogTypeConsume, CreatedAt: 25, Username: "alice"},
	}).Error)
	rows, err := GetUpstreamWindowStats(20, 25, "alice")
	require.NoError(t, err)
	require.Len(t, rows, 4)
	for _, row := range rows[:2] {
		require.Equal(t, "unmatched", row.Status)
		require.Nil(t, row.Snapshot)
		require.Zero(t, row.LocalAccountID)
	}
	require.Equal(t, "current", rows[2].Status)
	require.Nil(t, rows[2].Snapshot.Utilization)
	require.EqualValues(t, 1, rows[2].Requests)
	require.Zero(t, rows[2].StartedAt)
	require.Zero(t, rows[2].ResetsAt)
	require.Positive(t, rows[2].FirstSeenAt)
	require.Equal(t, "historical", rows[3].Status)
	// A later successful poll omitted both timestamps. Keep earlier boundaries
	// for this opaque ID, not the next window whose ID differs only in case.
	require.Equal(t, time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC).Unix(), rows[3].StartedAt)
	require.Equal(t, time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC).Unix(), rows[3].ResetsAt)
	require.EqualValues(t, 10, rows[3].FirstCall)
	require.EqualValues(t, 20, rows[3].LastCall)
	require.Equal(t, 90.0, *rows[3].Snapshot.Utilization)
	require.EqualValues(t, 42, *rows[3].Snapshot.WindowStats.Requests)
	require.EqualValues(t, 2, rows[3].Requests)
	require.EqualValues(t, 10, rows[3].Quota)
	require.EqualValues(t, 9, rows[3].PromptTokens+rows[3].CompletionTokens)
	page := &common.PageInfo{Page: 2, PageSize: 2}
	second, err := QueryUpstreamWindowStats(t.Context(), 20, 25, "alice", "", page)
	require.NoError(t, err)
	require.Equal(t, 4, page.Total)
	require.Equal(t, rows[2:], second)
	page.Page, page.PageSize = 1, 1
	matches, err := QueryUpstreamWindowStats(t.Context(), 20, 25, "alice", "  OtHER  ", page)
	require.NoError(t, err)
	require.Equal(t, 1, page.Total)
	require.Len(t, matches, 1)
	require.Equal(t, other.WindowKey, matches[0].WindowKey)
	require.Zero(t, matches[0].FirstSeenAt)
	require.EqualValues(t, 23, matches[0].FirstCall)
	require.EqualValues(t, 23, matches[0].LastCall)
	week = `{"utilization":1}`
	poll()
	rows, err = GetUpstreamWindowStats(22, 22, "")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "stale", rows[0].Status, "missing ID is not evidence of a reset")
	require.Nil(t, rows[0].Snapshot.Utilization)
	require.NoError(t, DeleteUpstreamUsage(id))
	require.NoError(t, model.DB.Model(&model.UpstreamWindowSnapshot{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestUpstreamWindowObservations(t *testing.T) {
	setupUpstreamUsageDB(t)
	window := model.NewUpstreamWindow("https://example.test", 1, "opaque")
	save := func(at, start, reset int64) {
		require.NoError(t, model.SaveUpstreamUsageResult(1, `{}`, at, "", &model.UpstreamWindowSnapshot{
			WindowKey: window.WindowKey, ProviderID: 1, StartedAt: start, ResetsAt: reset,
		}))
	}
	read := func() model.UpstreamWindowSnapshot {
		var row model.UpstreamWindowSnapshot
		require.NoError(t, model.DB.Where("window_key = ?", window.WindowKey).Take(&row).Error)
		return row
	}
	save(100, 50, 0)
	save(150, 0, 500)
	save(200, 0, 0)
	row := read()
	require.EqualValues(t, 100, row.FirstSeenAt)
	require.EqualValues(t, 200, row.FetchedAt)
	require.EqualValues(t, 50, row.StartedAt)
	require.EqualValues(t, 500, row.ResetsAt)
	// On upgrade the previous fetch may be the sole observation left.
	require.NoError(t, model.DB.Model(&row).Update("first_seen_at", nil).Error)
	save(300, 0, 510)
	row = read()
	require.EqualValues(t, 200, row.FirstSeenAt)
	require.EqualValues(t, 510, row.ResetsAt)
}
