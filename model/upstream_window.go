package model

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"
	"net/url"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UpstreamWindow is embedded in settled logs. A fixed, case-sensitive digest
// keeps the lookup index small and independent of the database collation.
// The original triple remains available even for unconfigured upstreams.
type UpstreamWindow struct {
	WindowKey   string `json:"window_key" gorm:"size:64;index:idx_logs_window_activity,priority:3;index:idx_logs_window_totals,priority:1"`
	FiveHourKey string `json:"five_hour_key,omitempty" gorm:"size:64;index:idx_logs_five_hour_key"`
	BaseURL     string `json:"base_url" gorm:"type:text"`
	AccountID   int64  `json:"account_id"`
	WindowID    string `json:"window_id" gorm:"type:text"`
}

func UpstreamWindowBaseURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	case "http", "https":
	default:
		return ""
	}
	u.Host = strings.ToLower(u.Host)
	if (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
		u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = nil, "", false, "", ""
	return strings.TrimRight(u.String(), "/")
}

// A log can identify the account before the upstream has an active window.
// Only a complete pair receives a key for snapshots and aggregation.
func NewUpstreamWindow(rawURL string, accountID int64, windowID string) *UpstreamWindow {
	if accountID <= 0 {
		return nil
	}
	baseURL := UpstreamWindowBaseURL(rawURL)
	if baseURL == "" {
		return nil
	}
	return makeUpstreamWindow(baseURL, accountID, windowID)
}

// Local windows cannot collide with a remotely configured HTTP(S) provider.
const LocalOpenAIProvider = "local://openai"

func LocalOpenAIWindow(id int, windowID string) *UpstreamWindow {
	return makeUpstreamWindow(LocalOpenAIProvider, int64(id), windowID)
}

func LocalOpenAIFiveHourKey(id int, windowID string) string {
	if windowID == "" {
		return ""
	}
	return LocalOpenAIWindow(id, "5h:"+windowID).WindowKey
}

func makeUpstreamWindow(baseURL string, accountID int64, windowID string) *UpstreamWindow {
	if strings.TrimSpace(windowID) == "" {
		return &UpstreamWindow{BaseURL: baseURL, AccountID: accountID}
	}
	key := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%s", baseURL, accountID, windowID)))
	return &UpstreamWindow{WindowKey: fmt.Sprintf("%x", key), BaseURL: baseURL, AccountID: accountID, WindowID: windowID}
}

// One last successful snapshot per observed window, not one row per poll.
// Never join the primary DB to LOG_DB: they may be on different servers.
type UpstreamWindowSnapshot struct {
	WindowKey      string `gorm:"size:64;primaryKey"`
	ProviderID     int    `gorm:"index"`
	LocalAccountID int
	FirstSeenAt    int64
	StartedAt      int64
	ResetsAt       int64
	FetchedAt      int64
	UsageJSON      string `gorm:"type:text"`
}

func (snapshot *UpstreamWindowSnapshot) save(tx *gorm.DB) error {
	// Partial polls must not erase known boundaries. For pre-migration rows,
	// the previous successful observation is the first one we know about.
	snapshot.FirstSeenAt = snapshot.FetchedAt
	columns := []string{"provider_id", "local_account_id", "fetched_at", "usage_json"}
	if snapshot.StartedAt > 0 {
		columns = append(columns, "started_at")
	}
	if snapshot.ResetsAt > 0 {
		columns = append(columns, "resets_at")
	}
	first := clause.Column{Table: clause.CurrentTable, Name: "first_seen_at"}
	last := clause.Column{Table: clause.CurrentTable, Name: "fetched_at"}
	// Read fetched_at before replacing it (MySQL evaluates updates in order).
	updates := clause.Set{{Column: clause.Column{Name: "first_seen_at"}, Value: gorm.Expr(
		"CASE WHEN ? > 0 THEN ? WHEN ? > 0 THEN ? ELSE ? END", first, first, last, last, snapshot.FetchedAt)}}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "window_key"}},
		DoUpdates: append(updates, clause.AssignmentColumns(columns)...),
	}).Create(snapshot).Error
}

func LoadUpstreamWindowSnapshots(ctx context.Context, keys []string, searchOnly bool) (map[string]UpstreamWindowSnapshot, error) {
	result := make(map[string]UpstreamWindowSnapshot, len(keys))
	for batch := range slices.Chunk(keys, 500) {
		var rows []UpstreamWindowSnapshot
		q := DB.WithContext(ctx).Where("window_key IN ?", batch)
		if searchOnly {
			q = q.Select("window_key", "local_account_id")
		}
		if err := q.Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.WindowKey] = row
		}
	}
	return result, nil
}

// Look up only the accounts in the result, never credentials, group bindings
// or subscription data. Search only needs display fields, not usage JSON.
func ListUpstreamWindowProviders(ctx context.Context, ids []int64, searchOnly bool) ([]UpstreamUsageProvider, error) {
	var providers []UpstreamUsageProvider
	if err := DB.WithContext(ctx).Select("id", "name", "base_url", "interval_minutes", "last_sync_error").Order("id").Find(&providers).Error; err != nil {
		return nil, err
	}
	byID := make(map[int]*UpstreamUsageProvider, len(providers))
	for i := range providers {
		byID[providers[i].ID] = &providers[i]
	}
	columns := []string{"id", "provider_id", "account_id", "name", "email", "fetched_at"}
	if !searchOnly {
		columns = append(columns, "usage_json", "last_error")
	}
	slices.Sort(ids)
	for batch := range slices.Chunk(slices.Compact(ids), 500) {
		var accounts []UpstreamUsageAccount
		if err := DB.WithContext(ctx).Select(columns).Where("account_id IN ?", batch).Find(&accounts).Error; err != nil {
			return nil, err
		}
		for _, account := range accounts {
			if p := byID[account.ProviderID]; p != nil {
				p.Accounts = append(p.Accounts, account)
			}
		}
	}
	return providers, nil
}

type UpstreamWindowTotals struct {
	UpstreamWindow
	Requests         int64     `json:"requests"`
	PromptTokens     int64     `json:"prompt_tokens"`
	CompletionTokens int64     `json:"completion_tokens"`
	Quota            money.USD `json:"quota"`
	FirstCall        int64     `json:"first_call"`
	LastCall         int64     `json:"last_call"`
}

func windowConsumption(ctx context.Context, username string) *gorm.DB {
	q := LOG_DB.WithContext(ctx).Model(&Log{}).Where("type = ?", LogTypeConsume)
	if username != "" {
		q = q.Where("username = ?", username)
	}
	return q
}

// Only scan keys in the selected date range. Look up one log per distinct
// key through the totals index, preserving the whole-window last-call order
// without sorting or aggregating the full log payloads for every window.
func ActiveUpstreamWindows(ctx context.Context, start, end int64, username string) ([]UpstreamWindow, error) {
	activity := windowConsumption(ctx, username).Distinct("upstream_window_key").
		Where("created_at BETWEEN ? AND ? AND upstream_window_key <> ''", start, end)
	latest := windowConsumption(ctx, username).Select("id").
		Where("upstream_window_key = activity.upstream_window_key").
		Order("created_at DESC").Limit(1)
	var windows []UpstreamWindow
	err := LOG_DB.WithContext(ctx).Table("(?) AS activity", activity).
		Joins("JOIN logs AS l ON l.id = (?)", latest).
		Select(`l.upstream_window_key AS window_key, l.upstream_base_url AS base_url,
			l.upstream_account_id AS account_id, l.upstream_window_id AS window_id`).
		Order("l.created_at DESC, l.upstream_window_key").Scan(&windows).Error
	return windows, err
}

// Both durations use the same settlement fields as the weekly audit. A
// missing group means no attributed consumption, not a measured zero.
func sumWindowKeys(ctx context.Context, keys []string, username string, fiveHour bool, totals map[string]UpstreamWindowTotals) error {
	column := "upstream_window_key"
	if fiveHour {
		column = "upstream_five_hour_key"
	}
	for batch := range slices.Chunk(keys, 500) {
		var rows []UpstreamWindowTotals
		err := windowConsumption(ctx, username).Where(column+" IN ?", batch).
			Select(column + ` AS window_key, COUNT(*) AS requests,
				SUM(prompt_tokens) AS prompt_tokens, SUM(completion_tokens) AS completion_tokens,
				SUM(quota) AS quota, MIN(created_at) AS first_call, MAX(created_at) AS last_call`).
			Group(column).Scan(&rows).Error
		if err != nil {
			return err
		}
		for _, row := range rows {
			totals[row.WindowKey] = row
		}
	}
	return nil
}

func SumOpenAIWindowKeys(ctx context.Context, fiveHour, sevenDay []string) (map[string]UpstreamWindowTotals, error) {
	if LOG_DB == nil {
		return nil, nil
	}
	totals := make(map[string]UpstreamWindowTotals, len(fiveHour)+len(sevenDay))
	if err := sumWindowKeys(ctx, sevenDay, "", false, totals); err != nil {
		return nil, err
	}
	// During a rolling upgrade the new column may not be available yet.
	// Keep already-read weekly totals if the short-window query fails.
	err := sumWindowKeys(ctx, fiveHour, "", true, totals)
	return totals, err
}

// Only sum the requested page. Dates select windows but never truncate their
// retained logs; the username restriction applies to both phases.
func SumUpstreamWindows(ctx context.Context, windows []UpstreamWindow, username string) ([]UpstreamWindowTotals, error) {
	keys := make([]string, len(windows))
	for i, w := range windows {
		keys[i] = w.WindowKey
	}
	byKey := make(map[string]UpstreamWindowTotals, len(keys))
	if err := sumWindowKeys(ctx, keys, username, false, byKey); err != nil {
		return nil, err
	}
	result := make([]UpstreamWindowTotals, 0, len(windows))
	for _, w := range windows {
		if row, ok := byKey[w.WindowKey]; ok {
			row.UpstreamWindow = w
			result = append(result, row)
		}
	}
	return result, nil
}
