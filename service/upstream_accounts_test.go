package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpstreamUsageAccountSync(t *testing.T) {
	setupUpstreamUsageDB(t)
	const expiry = "2026-12-16T18:07:19+00:00"
	const first = `{"code":0,"data":{"page":1,"pages":2,"total":2,"items":[{"id":17,"name":"  Aurora  ","status":"active","credentials":{"email":"a@example.org","plan_type":"pro","expires_at":"wrong","subscription_expires_at":"` + expiry + `","access_token":"ignored"},"extra":{"email":"fallback@example.org"}}]}}`
	const second = `{"code":0,"data":{"page":2,"pages":2,"total":2,"items":[{"id":18,"status":"disabled","credentials":{"plan_type":"prolite"},"extra":{"email":"b@example.org"}}]}}`
	pages := []string{first, second}
	var refreshes int
	var usagePaths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/refresh" {
			refreshes++
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"new","refresh_token":"rotated"}}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer new" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/v1/admin/accounts" {
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			assert.Equal(t, fmt.Sprintf("page=%d&page_size=20&platform=&status=&type=&privacy_mode=&group=&search=&lite=1&include_scheduler_score=0&sort_by=name&sort_order=asc&timezone=Asia%%2FHong_Kong", page), r.URL.RawQuery)
			if page < 1 || page > len(pages) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(pages[page-1]))
			return
		}
		usagePaths = append(usagePaths, r.URL.Path)
		_, _ = w.Write([]byte(`{"code":0,"data":{"seven_day":{"utilization":25}}}`))
	}))
	defer server.Close()
	input := model.UpstreamUsageProviderInput{Name: "One", BaseURL: server.URL, IntervalMinutes: 5, AccessToken: "old", RefreshToken: "refresh"}
	one, err := SaveUpstreamUsage(0, input)
	require.NoError(t, err)
	require.NoError(t, PollUpstreamUsage(context.Background(), one, false))
	require.Equal(t, 1, refreshes)
	require.Equal(t, []string{"/api/v1/admin/accounts/17/usage", "/api/v1/admin/accounts/18/usage"}, usagePaths)
	input.Name, input.AccessToken = "Two", "new"
	two, err := SaveUpstreamUsage(0, input)
	require.NoError(t, err)
	require.NoError(t, PollUpstreamUsage(context.Background(), two, false))
	views, err := ListUpstreamUsage()
	require.NoError(t, err)
	require.Len(t, views, 2)
	require.Len(t, views[0].Accounts, 2)
	a := views[0].Accounts[0]
	require.True(t, a.Available)
	require.Equal(t, "Aurora", a.Name)
	require.Equal(t, "a@example.org", a.Email)
	require.Equal(t, "pro", a.SubscriptionTier)
	require.Equal(t, expiry, a.SubscriptionExpiresAt)
	require.Equal(t, "active", a.Status)
	require.Equal(t, "b@example.org", views[0].Accounts[1].Email)
	require.Equal(t, "disabled", views[0].Accounts[1].Status)
	require.Equal(t, a.AccountID, views[1].Accounts[0].AccountID)
	require.NotEqual(t, a.ID, views[1].Accounts[0].ID)
	require.Error(t, SetUpstreamAccountGroups(two, a.ID, []string{"shared"}))
	require.NoError(t, SetUpstreamAccountGroups(one, a.ID, []string{"shared"}))

	// An incomplete listing must not change even the first page's metadata.
	pages[0] = strings.Replace(first, "active", "paused", 1)
	for _, invalid := range []string{`{"code":1,"message":"sensitive"}`, first, strings.Replace(second, `"id":18`, `"id":17`, 1), `{"code":0,"data":{"total":2,"items":[]}}`} {
		pages[1] = invalid
		require.Error(t, PollUpstreamUsage(context.Background(), one, false))
		views, err = ListUpstreamUsage()
		require.NoError(t, err)
		require.NotEmpty(t, views[0].LastSyncError)
		require.NotContains(t, views[0].LastSyncError, "sensitive")
		require.Len(t, views[0].Accounts, 2)
		require.Equal(t, "active", views[0].Accounts[0].Status)
		require.False(t, views[0].Accounts[0].Available)
		require.NotNil(t, views[0].Accounts[0].Usage)
	}
	require.Len(t, usagePaths, 4)
	pages = []string{`{"code":0,"data":{"total":1,"items":[{"id":17,"status":"paused"}]}}`}
	require.NoError(t, PollUpstreamUsage(context.Background(), one, false))
	views, err = ListUpstreamUsage()
	require.NoError(t, err)
	require.Len(t, views[0].Accounts, 1)
	require.Len(t, views[1].Accounts, 2)
	require.Empty(t, views[0].LastSyncError)
	require.Equal(t, a.ID, views[0].Accounts[0].ID)
	require.Equal(t, "paused", views[0].Accounts[0].Status)
	require.Empty(t, views[0].Accounts[0].Name)
	require.Empty(t, views[0].Accounts[0].Email)
	require.Equal(t, []string{"shared"}, views[0].Accounts[0].Groups)
	require.Empty(t, views[1].Accounts[0].Groups)
	pages[0] = `{"code":0,"data":{"total":0,"items":[],"page":1,"pages":0}}`
	require.NoError(t, PollUpstreamUsage(context.Background(), one, false))
	views, err = ListUpstreamUsage()
	require.NoError(t, err)
	require.Empty(t, views[0].Accounts)
	require.Len(t, views[1].Accounts, 2)
}

func TestUpstreamUsageAllAccountPages(t *testing.T) {
	setupUpstreamUsageDB(t)
	const count = 201 // Above the old manual configuration limit.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if r.URL.Path != "/api/v1/admin/accounts" || page < 1 || page > 11 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		items := []map[string]int{}
		for id := (page-1)*20 + 1; id <= min(page*20, count); id++ {
			items = append(items, map[string]int{"id": id})
		}
		body, err := common.Marshal(map[string]any{"code": 0, "data": map[string]any{
			"total": count, "page": page, "page_size": 20, "pages": 11, "items": items,
		}})
		assert.NoError(t, err)
		_, _ = w.Write(body)
	}))
	defer server.Close()
	id, err := SaveUpstreamUsage(0, model.UpstreamUsageProviderInput{BaseURL: server.URL, AccessToken: "test", RefreshToken: "test", IntervalMinutes: 5})
	require.NoError(t, err)
	provider, err := model.GetUpstreamUsageProvider(id)
	require.NoError(t, err)
	canRefresh := true
	accounts, err := fetchUpstreamAccounts(context.Background(), provider, &canRefresh)
	require.NoError(t, err)
	require.Len(t, accounts, count)
	require.NoError(t, model.SyncUpstreamUsageAccounts(id, accounts))
	views, err := ListUpstreamUsage()
	require.NoError(t, err)
	require.Len(t, views[0].Accounts, count)
	require.EqualValues(t, count, views[0].Accounts[count-1].AccountID)
}
