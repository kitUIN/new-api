package model

import (
	"context"
	"slices"

	"github.com/QuantumNous/new-api/pkg/money"
)

// OpenAIWindowTotals measures account usage independently of the user's bill.
type OpenAIWindowTotals struct {
	Requests     int64
	Tokens       int64
	StandardCost money.USD
}

func SumOpenAIWindowKeys(ctx context.Context, fiveHour, sevenDay []string) (map[string]OpenAIWindowTotals, error) {
	if LOG_DB == nil {
		return nil, nil
	}
	totals := make(map[string]OpenAIWindowTotals, len(fiveHour)+len(sevenDay))
	if err := sumOpenAIWindows(ctx, "upstream_window_key", sevenDay, totals); err != nil {
		return nil, err
	}
	// Keep weekly results available if the short-window query fails.
	err := sumOpenAIWindows(ctx, "upstream_five_hour_key", fiveHour, totals)
	return totals, err
}

func sumOpenAIWindows(ctx context.Context, column string, keys []string, totals map[string]OpenAIWindowTotals) error {
	for batch := range slices.Chunk(keys, 500) {
		var rows []struct {
			OpenAIWindowTotals
			WindowKey string
			Priced    int64
		}
		err := windowConsumption(ctx, "").Where(column+" IN ?", batch).
			Select(column + ` AS window_key, COUNT(*) AS requests,
				COALESCE(SUM(prompt_tokens), 0) + COALESCE(SUM(completion_tokens), 0) AS tokens,
				COUNT(upstream_standard_cost) AS priced, SUM(upstream_standard_cost) AS standard_cost`).
			Group(column).Scan(&rows).Error
		if err != nil {
			return err
		}
		var legacy []string
		for _, row := range rows {
			if row.Priced < row.Requests {
				legacy = append(legacy, row.WindowKey)
			}
		}
		costs, err := legacyOpenAICosts(ctx, column, legacy)
		if err != nil {
			return err
		}
		for _, row := range rows {
			row.StandardCost += costs[row.WindowKey]
			totals[row.WindowKey] = row.OpenAIWindowTotals
		}
	}
	return nil
}

// Only in-flight windows from before the upgrade need their log snapshots.
// Stream those rows to avoid holding a week's worth of log metadata in memory.
func legacyOpenAICosts(ctx context.Context, column string, keys []string) (map[string]money.USD, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	rows, err := windowConsumption(ctx, "").Where(column+" IN ? AND upstream_standard_cost IS NULL", keys).
		Select(column + `, COALESCE(prompt_tokens, 0), COALESCE(completion_tokens, 0),
			COALESCE(cache_tokens, 0), COALESCE(cache_creation_tokens, 0), quota, COALESCE(other, '')`).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	costs := make(map[string]money.USD, len(keys))
	for rows.Next() {
		var key string
		var log Log
		if err := rows.Scan(&key, &log.PromptTokens, &log.CompletionTokens, &log.CacheTokens, &log.CacheCreationTokens, &log.Quota, &log.Other); err != nil {
			return nil, err
		}
		costs[key] += log.openAIStandardCost()
	}
	return costs, rows.Err()
}
