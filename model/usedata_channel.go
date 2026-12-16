package model

import (
	"context"
	"fmt"

	"github.com/QuantumNous/new-api/types"
	"gorm.io/gorm"
)

// QuotaData has no channel dimension. Use the final channel on each retained
// consumption log, not the channel's current groups or individual retry attempts.
func channelConsumption(ctx context.Context, start, end int64) *gorm.DB {
	return LOG_DB.WithContext(ctx).Model(&Log{}).
		Where("type = ? AND channel_id > 0 AND created_at BETWEEN ? AND ?", LogTypeConsume, start, end)
}

func GetChannelQuotaUsers(ctx context.Context, start, end int64) ([]*QuotaDataUser, error) {
	users := make([]*QuotaDataUser, 0)
	err := channelConsumption(ctx, start, end).Where("user_id > 0").
		Select("user_id, MAX(username) AS username, SUM(quota) AS quota").
		Group("user_id").Scan(&users).Error
	if err != nil {
		return nil, err
	}
	return users, attachQuotaDataUserProfiles(users)
}

type ChannelQuotaData struct {
	QuotaDataUser
	ChannelID        int    `json:"channel_id"`
	ChannelName      string `json:"channel_name,omitempty" gorm:"-"`
	ModelName        string `json:"model_name,omitempty"`
	Count            int64  `json:"count"`
	TokenUsed        int64  `json:"token_used"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`

	LatencyCount         int64 `json:"latency_count,omitempty"`
	TotalLatencyMs       int64 `json:"total_latency_ms,omitempty"`
	TotalTTFTMs          int64 `json:"total_ttft_ms,omitempty" gorm:"column:total_ttft_ms"`
	TTFTCount            int64 `json:"ttft_count,omitempty"`
	PerfCompletionTokens int64 `json:"perf_completion_tokens,omitempty"`
	TotalTPSLatencyMs    int64 `json:"total_tps_latency_ms,omitempty" gorm:"column:total_tps_latency_ms"`
}

const channelUsageTotals = `COUNT(*) AS count, SUM(quota) AS quota,
	SUM(prompt_tokens) AS prompt_tokens, SUM(completion_tokens) AS completion_tokens,
	SUM(cache_tokens) AS cache_read_tokens, SUM(cache_creation_tokens) AS cache_write_tokens`

const channelTimingTotals = `SUM(CASE WHEN latency_ms > 0 THEN 1 ELSE 0 END) AS latency_count,
	SUM(CASE WHEN latency_ms > 0 THEN latency_ms ELSE 0 END) AS total_latency_ms,
	SUM(CASE WHEN ttft_ms > 0 THEN 1 ELSE 0 END) AS ttft_count,
	SUM(CASE WHEN ttft_ms > 0 THEN ttft_ms ELSE 0 END) AS total_ttft_ms,
	SUM(CASE WHEN completion_tokens > 0 AND latency_ms > 0 THEN completion_tokens ELSE 0 END) AS perf_completion_tokens,
	SUM(CASE WHEN completion_tokens > 0 AND latency_ms > 0 THEN latency_ms ELSE 0 END) AS total_tps_latency_ms`

// Only read the large metadata column when explicitly requested. Older logs
// may only have frt (milliseconds) and use_time (whole seconds).
func channelTimingSource(query *gorm.DB) *gorm.DB {
	var timing string
	switch query.Dialector.Name() {
	case "postgres":
		timing = `COALESCE((NULLIF(other, '')::json ->> 'total_ms')::bigint, use_time * 1000) AS latency_ms,
			COALESCE(NULLIF(other, '')::json ->> 'first_response_ms', NULLIF(other, '')::json ->> 'frt')::bigint AS ttft_ms`
	case "mysql":
		timing = `COALESCE(CASE WHEN JSON_VALID(other) THEN CAST(JSON_EXTRACT(other, '$.total_ms') AS SIGNED) END, use_time * 1000) AS latency_ms,
			CASE WHEN JSON_VALID(other) THEN CAST(COALESCE(JSON_EXTRACT(other, '$.first_response_ms'), JSON_EXTRACT(other, '$.frt')) AS SIGNED) END AS ttft_ms`
	default: // SQLite
		timing = `COALESCE(CASE WHEN json_valid(other) THEN json_extract(other, '$.total_ms') END, use_time * 1000) AS latency_ms,
			CASE WHEN json_valid(other) THEN COALESCE(json_extract(other, '$.first_response_ms'), json_extract(other, '$.frt')) END AS ttft_ms`
	}
	return query.Select(`channel_id, model_name, quota, prompt_tokens, completion_tokens, cache_tokens, cache_creation_tokens, ` + timing)
}

func GetChannelQuotaData(ctx context.Context, start, end int64, userID int, dimension string, performance bool) ([]ChannelQuotaData, error) {
	query := channelConsumption(ctx, start, end)
	if userID > 0 {
		query = query.Where("user_id = ?", userID)
	}
	var fields, groupBy string
	switch dimension {
	case "model":
		groupBy = "channel_id, model_name"
		fields = groupBy + ", " + channelUsageTotals
		if performance && userID == 0 {
			query = LOG_DB.WithContext(ctx).Table("(?) AS samples", channelTimingSource(query))
			fields += ", " + channelTimingTotals
		}
	case "user":
		groupBy = "channel_id, user_id"
		fields = groupBy + ", MAX(username) AS username, " + channelUsageTotals
	default:
		return nil, fmt.Errorf("unsupported channel breakdown: %s", dimension)
	}

	rows := make([]ChannelQuotaData, 0)
	if err := query.Select(fields).Group(groupBy).Scan(&rows).Error; err != nil || len(rows) == 0 {
		return rows, err
	}
	// Logs and profiles may live in different databases. Only fetch display
	// fields; a deleted channel still has a distinct historical ID.
	ids := types.NewSet[int]()
	var users []*QuotaDataUser
	for i := range rows {
		row := &rows[i]
		ids.Add(row.ChannelID)
		// Logged input already includes cache reads and writes.
		row.TokenUsed = row.PromptTokens + row.CompletionTokens
		if dimension == "user" {
			users = append(users, &row.QuotaDataUser)
		}
	}
	if err := attachQuotaDataUserProfiles(users); err != nil {
		return nil, err
	}
	var channels []struct {
		ID   int
		Name string
	}
	if err := DB.WithContext(ctx).Model(&Channel{}).Select("id, name").Where("id IN ?", ids.Items()).Scan(&channels).Error; err != nil {
		return nil, err
	}
	names := make(map[int]string, len(channels))
	for _, channel := range channels {
		names[channel.ID] = channel.Name
	}
	for i := range rows {
		rows[i].ChannelName = names[rows[i].ChannelID]
	}
	return rows, nil
}
