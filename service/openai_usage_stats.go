package service

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// Only enrich response objects. Persisting local totals in an upstream snapshot
// would freeze them before settlement and make them look like upstream figures.
type openAIUsageQuery struct {
	fiveHour, sevenDay []string
	windows            map[string]*UpstreamUsageWindow
}

func (q *openAIUsageQuery) add(id int, usage *UpstreamUsageData, now int64) {
	if usage == nil || id <= 0 {
		return
	}
	if q.windows == nil {
		q.windows = make(map[string]*UpstreamUsageWindow)
	}
	if w := usage.FiveHour; w != nil && windowTimestamp(w.ResetsAt) > now {
		key := model.LocalOpenAIFiveHourKey(id, model.OpenAIFiveHourID(w))
		q.fiveHour = append(q.fiveHour, key)
		q.windows[key] = w
	}
	if w := usage.SevenDay; w != nil && w.WindowID != "" && windowTimestamp(w.ResetsAt) > now {
		key := model.LocalOpenAIWindow(id, w.WindowID).WindowKey
		q.sevenDay = append(q.sevenDay, key)
		q.windows[key] = w
	}
}

// Public group polling can have many simultaneous readers. Cache only the
// last set of totals, never identities, bindings, percentages or role data.
var groupWindowTotals struct {
	sync.Mutex
	fiveHour, sevenDay []string
	expires            time.Time
	rows               map[string]model.OpenAIWindowTotals
}

func (q *openAIUsageQuery) groupTotals(ctx context.Context) (map[string]model.OpenAIWindowTotals, error) {
	cache := &groupWindowTotals
	cache.Lock()
	defer cache.Unlock()
	if time.Now().Before(cache.expires) && slices.Equal(cache.fiveHour, q.fiveHour) && slices.Equal(cache.sevenDay, q.sevenDay) {
		return cache.rows, nil
	}
	rows, err := model.SumOpenAIWindowKeys(ctx, q.fiveHour, q.sevenDay)
	if err == nil {
		cache.rows, cache.fiveHour, cache.sevenDay = rows, q.fiveHour, q.sevenDay
		cache.expires = time.Now().Add(10 * time.Second)
	}
	return rows, err
}

func (q *openAIUsageQuery) fill(ctx context.Context, group bool) {
	if len(q.windows) == 0 {
		return
	}
	var rows map[string]model.OpenAIWindowTotals
	var err error
	if group {
		rows, err = q.groupTotals(ctx)
	} else {
		rows, err = model.SumOpenAIWindowKeys(ctx, q.fiveHour, q.sevenDay)
	}
	if err != nil && ctx.Err() == nil {
		common.SysError("读取 OpenAI 账号周期消费统计失败: " + err.Error())
	}
	for key, window := range q.windows {
		row, ok := rows[key]
		if !ok {
			continue
		}
		cost := row.StandardCost.Float64()
		window.WindowStats = &UpstreamUsageStats{
			Requests: &row.Requests, Tokens: row.Tokens,
			Cost: cost, StandardCost: cost,
		}
		// Keep the original cost for weighting the multi-account battery.
		if row.ContextSurcharge > 0 {
			window.WindowStats.CostWithoutLongContext = common.GetPointer((row.StandardCost - row.ContextSurcharge).Float64())
		}
	}
}

func ListOpenAIAccounts(ctx context.Context, includeStats bool) ([]model.OpenAIAccount, error) {
	accounts, err := model.ListOpenAIAccounts()
	if err != nil || !includeStats {
		return accounts, err
	}
	var query openAIUsageQuery
	now := time.Now().Unix()
	for i := range accounts {
		query.add(accounts[i].ID, accounts[i].Usage, now)
	}
	query.fill(ctx, false)
	return accounts, nil
}

func OpenAIAccountWindowStats(ctx context.Context) (map[int]*UpstreamUsageData, error) {
	snapshots, err := model.OpenAIUsageSnapshots(ctx)
	if err != nil {
		return nil, err
	}
	var query openAIUsageQuery
	now := time.Now().Unix()
	for id, usage := range snapshots {
		query.add(id, usage, now)
	}
	query.fill(ctx, false)
	return snapshots, nil
}

func ListGroupUpstreamUsage(ctx context.Context, viewRole int) ([]UpstreamUsageProviderView, error) {
	providers, err := ListBoundUpstreamUsage(viewRole)
	if err != nil {
		return nil, err
	}
	var query openAIUsageQuery
	now := time.Now().Unix()
	for _, p := range providers {
		for _, a := range p.Accounts {
			// Only explicitly bound local accounts have negative row IDs.
			if a.ID < 0 {
				query.add(-a.ID, a.Usage, now)
			}
		}
	}
	query.fill(ctx, true)
	return providers, nil
}
