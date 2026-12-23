package service

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

type UpstreamWindowStat struct {
	model.UpstreamWindowTotals
	ProviderName   string               `json:"provider_name,omitempty"`
	LocalAccountID int                  `json:"local_account_id,omitempty"`
	AccountName    string               `json:"account_name,omitempty"`
	Email          string               `json:"email,omitempty"`
	Status         string               `json:"status"`
	FirstSeenAt    int64                `json:"first_seen_at,omitempty"`
	StartedAt      int64                `json:"started_at,omitempty"`
	ResetsAt       int64                `json:"resets_at,omitempty"`
	FetchedAt      int64                `json:"fetched_at,omitempty"`
	Snapshot       *UpstreamUsageWindow `json:"snapshot,omitempty"`
}

// Only use explicit upstream timestamps. A first observation isn't a reset,
// and neither the window ID nor a fixed seven-day offset defines a boundary.
func windowTimestamp(value string) int64 {
	if t, err := time.Parse(time.RFC3339, value); err == nil && t.Unix() > 0 {
		return t.Unix()
	}
	return 0
}

type windowAccountKey struct {
	baseURL string
	id      int64
}

type windowIndex struct {
	names     map[string]string
	accounts  map[windowAccountKey]UpstreamUsageAccountView
	snapshots map[string]model.UpstreamWindowSnapshot
}

func loadWindowIndex(ctx context.Context, windows []model.UpstreamWindow, searchOnly bool) (*windowIndex, error) {
	keys := make([]string, len(windows))
	ids := make([]int64, len(windows))
	var localIDs []int64
	for i, w := range windows {
		if w.BaseURL == model.LocalOpenAIProvider {
			localIDs = append(localIDs, w.AccountID)
		}
		keys[i], ids[i] = w.WindowKey, w.AccountID
	}
	snapshots, err := model.LoadUpstreamWindowSnapshots(ctx, keys, searchOnly)
	if err != nil {
		return nil, err
	}
	providers, err := upstreamUsageViews(model.ListUpstreamWindowProviders(ctx, ids, searchOnly))
	if err != nil {
		return nil, err
	}
	index := &windowIndex{names: make(map[string]string), accounts: make(map[windowAccountKey]UpstreamUsageAccountView), snapshots: snapshots}
	if len(localIDs) > 0 {
		rows, err := model.OpenAIWindowAccounts(localIDs)
		if err != nil {
			return nil, err
		}
		index.names[model.LocalOpenAIProvider] = "OpenAI OAuth"
		for _, a := range rows {
			v := UpstreamUsageAccountView{UpstreamUsageAccount: a}
			if common.UnmarshalJsonStr(a.UsageJSON, &v.Usage) == nil && v.Usage != nil && v.Usage.SevenDay != nil {
				v.Available = windowTimestamp(v.Usage.SevenDay.ResetsAt) > time.Now().Unix() && time.Now().Unix()-a.FetchedAt <= 900
			}
			index.accounts[windowAccountKey{model.LocalOpenAIProvider, a.AccountID}] = v
		}
	}
	for _, provider := range providers {
		base := model.UpstreamWindowBaseURL(provider.BaseURL)
		index.names[base] = provider.Name
		for _, account := range provider.Accounts {
			key := windowAccountKey{base, account.AccountID}
			if previous, ok := index.accounts[key]; !ok || previous.FetchedAt < account.FetchedAt {
				index.accounts[key] = account
			}
		}
	}
	return index, nil
}

func (index *windowIndex) identity(w model.UpstreamWindow) (UpstreamWindowStat, UpstreamUsageAccountView) {
	account := index.accounts[windowAccountKey{w.BaseURL, w.AccountID}]
	localID := account.ID
	if localID == 0 {
		localID = index.snapshots[w.WindowKey].LocalAccountID
	}
	return UpstreamWindowStat{ProviderName: index.names[w.BaseURL], LocalAccountID: localID,
		AccountName: account.DisplayName(), Email: model.MaskedUpstreamEmail(account.Email)}, account
}

// Search only fields visible to the admin, including the masked (not raw) email.
func (index *windowIndex) matches(w model.UpstreamWindow, keyword string) bool {
	stat, _ := index.identity(w)
	for _, text := range []string{w.BaseURL, stat.ProviderName, stat.AccountName, stat.Email, w.WindowID, strconv.FormatInt(w.AccountID, 10)} {
		if strings.Contains(strings.ToLower(text), keyword) {
			return true
		}
	}
	return stat.LocalAccountID > 0 && strings.Contains(strconv.Itoa(stat.LocalAccountID), keyword)
}

func GetUpstreamWindowStats(start, end int64, username string) ([]UpstreamWindowStat, error) {
	return QueryUpstreamWindowStats(context.Background(), start, end, username, "", nil)
}

func QueryUpstreamWindowStats(ctx context.Context, start, end int64, username, keyword string, page *common.PageInfo) ([]UpstreamWindowStat, error) {
	windows, err := model.ActiveUpstreamWindows(ctx, start, end, username)
	if err != nil {
		return nil, err
	}
	if keyword = strings.ToLower(strings.TrimSpace(keyword)); keyword != "" && len(windows) > 0 {
		index, err := loadWindowIndex(ctx, windows, true)
		if err != nil {
			return nil, err
		}
		windows = slices.DeleteFunc(windows, func(w model.UpstreamWindow) bool { return !index.matches(w, keyword) })
	}
	if page != nil {
		page.Total = len(windows)
		page.PageSize = min(max(page.PageSize, 1), 100)
		page.Page = min(max(page.Page, 1), max(1, (page.Total+page.PageSize-1)/page.PageSize))
		windows = windows[page.GetStartIdx():min(page.GetEndIdx(), page.Total)]
	}
	totals, err := model.SumUpstreamWindows(ctx, windows, username)
	if err != nil || len(totals) == 0 {
		return []UpstreamWindowStat{}, err
	}
	index, err := loadWindowIndex(ctx, windows, false)
	if err != nil {
		return nil, err
	}
	result := make([]UpstreamWindowStat, 0, len(totals))
	for _, row := range totals {
		stat, account := index.identity(row.UpstreamWindow)
		stat.UpstreamWindowTotals, stat.Status = row, "unmatched"
		saved, ok := index.snapshots[row.WindowKey]
		stat.FirstSeenAt, stat.StartedAt, stat.ResetsAt = saved.FirstSeenAt, saved.StartedAt, saved.ResetsAt
		var current *UpstreamUsageWindow
		if account.Usage != nil {
			current = account.Usage.SevenDay
		}
		if current != nil && current.WindowID == row.WindowID {
			stat.Snapshot, stat.FetchedAt, stat.Status = current, account.FetchedAt, "stale"
			if account.Available {
				stat.Status = "current"
			}
		} else if ok {
			var usage UpstreamUsageData
			if err := common.UnmarshalJsonStr(saved.UsageJSON, &usage); err != nil {
				return nil, err
			}
			stat.Snapshot, stat.FetchedAt, stat.Status = usage.SevenDay, saved.FetchedAt, "stale"
			if current != nil && current.WindowID != "" && account.Available {
				stat.Status = "historical"
			}
		}
		// Old snapshots predate the dedicated boundary columns.
		if stat.Snapshot != nil {
			if stat.StartedAt == 0 {
				stat.StartedAt = windowTimestamp(stat.Snapshot.StartedAt)
			}
			if stat.ResetsAt == 0 {
				stat.ResetsAt = windowTimestamp(stat.Snapshot.ResetsAt)
			}
			if stat.FirstSeenAt == 0 {
				stat.FirstSeenAt = stat.FetchedAt
			}
		}
		result = append(result, stat)
	}
	return result, nil
}
