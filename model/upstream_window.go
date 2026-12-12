package model

import (
	"crypto/sha256"
	"fmt"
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
	WindowKey string `json:"window_key" gorm:"size:64;index"`
	BaseURL   string `json:"base_url" gorm:"type:text"`
	AccountID int64  `json:"account_id"`
	WindowID  string `json:"window_id" gorm:"type:text"`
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
	FetchedAt      int64
	UsageJSON      string `gorm:"type:text"`
}

func (snapshot *UpstreamWindowSnapshot) save(tx *gorm.DB) error {
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "window_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"provider_id", "local_account_id", "fetched_at", "usage_json"}),
	}).Create(snapshot).Error
}

func LoadUpstreamWindowSnapshots(keys []string) (map[string]UpstreamWindowSnapshot, error) {
	result := make(map[string]UpstreamWindowSnapshot, len(keys))
	for batch := range slices.Chunk(keys, 500) {
		var rows []UpstreamWindowSnapshot
		if err := DB.Where("window_key IN ?", batch).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.WindowKey] = row
		}
	}
	return result, nil
}

type UpstreamWindowTotals struct {
	UpstreamWindow
	Requests         int64 `json:"requests"`
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	Quota            int64 `json:"quota"`
	LastCall         int64 `json:"last_call"`
}

// The range selects active windows, not a slice of their usage. Keep the user
// constraint on both queries so a user filter cannot include other users' usage.
func GetUpstreamWindowTotals(start, end int64, username string) ([]UpstreamWindowTotals, error) {
	consumption := func() *gorm.DB {
		q := LOG_DB.Model(&Log{}).Where("type = ? AND upstream_window_key <> ''", LogTypeConsume)
		if username != "" {
			q = q.Where("username = ?", username)
		}
		return q
	}
	selected := consumption().Where("created_at BETWEEN ? AND ?", start, end).Distinct("upstream_window_key")
	var rows []UpstreamWindowTotals
	err := consumption().Where("upstream_window_key IN (?)", selected).
		Select(`upstream_window_key AS window_key, MAX(upstream_base_url) AS base_url,
			MAX(upstream_account_id) AS account_id, MAX(upstream_window_id) AS window_id,
			COUNT(*) AS requests, SUM(prompt_tokens) AS prompt_tokens,
			SUM(completion_tokens) AS completion_tokens, SUM(quota) AS quota, MAX(created_at) AS last_call`).
		Group("upstream_window_key").Order("last_call DESC, upstream_window_key").Scan(&rows).Error
	return rows, err
}
