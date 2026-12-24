package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"gorm.io/gorm"
)

const defaultPerfMetricsLimit = 200

const groupHealthLunaModel = "gpt-5.6-luna"

type PerfMetricBucket struct {
	Id                int    `json:"id"`
	BucketStart       int64  `json:"bucket_start" gorm:"bigint;uniqueIndex:idx_perf_metric_bucket"`
	BucketSeconds     int64  `json:"bucket_seconds" gorm:"bigint;uniqueIndex:idx_perf_metric_bucket"`
	ModelName         string `json:"model_name" gorm:"size:191;uniqueIndex:idx_perf_metric_bucket;index"`
	Group             string `json:"group" gorm:"size:191;uniqueIndex:idx_perf_metric_bucket;index"`
	RequestCount      int64  `json:"request_count" gorm:"bigint;default:0"`
	SuccessCount      int64  `json:"success_count" gorm:"bigint;default:0"`
	TestRequestCount  int64  `json:"test_request_count" gorm:"bigint;default:0"`
	LatencyCount      int64  `json:"latency_count" gorm:"bigint;default:0"`
	TotalLatencyMs    int64  `json:"total_latency_ms" gorm:"bigint;default:0"`
	TotalTTFTMs       int64  `json:"total_ttft_ms" gorm:"bigint;default:0"`
	TTFTCount         int64  `json:"ttft_count" gorm:"bigint;default:0"`
	CompletionTokens  int64  `json:"completion_tokens" gorm:"bigint;default:0"`
	TotalTPSLatencyMs int64  `json:"total_tps_latency_ms" gorm:"bigint;default:0"`
	CreatedAt         int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt         int64  `json:"updated_at" gorm:"bigint"`
}

// PerfGroupHealthMetricBucket stores combination-entry health metrics without
// duplicating requests in the general performance aggregates.
type PerfGroupHealthMetricBucket struct {
	Id                int    `json:"id"`
	BucketStart       int64  `json:"bucket_start" gorm:"bigint;uniqueIndex:idx_perf_group_health_metric_bucket"`
	BucketSeconds     int64  `json:"bucket_seconds" gorm:"bigint;uniqueIndex:idx_perf_group_health_metric_bucket"`
	Group             string `json:"group" gorm:"size:191;uniqueIndex:idx_perf_group_health_metric_bucket;index"`
	RequestCount      int64  `json:"request_count" gorm:"bigint;default:0"`
	SuccessCount      int64  `json:"success_count" gorm:"bigint;default:0"`
	TestRequestCount  int64  `json:"test_request_count" gorm:"bigint;default:0"`
	LatencyCount      int64  `json:"latency_count" gorm:"bigint;default:0"`
	TotalLatencyMs    int64  `json:"total_latency_ms" gorm:"bigint;default:0"`
	TotalTTFTMs       int64  `json:"total_ttft_ms" gorm:"bigint;default:0"`
	TTFTCount         int64  `json:"ttft_count" gorm:"bigint;default:0"`
	CompletionTokens  int64  `json:"completion_tokens" gorm:"bigint;default:0"`
	TotalTPSLatencyMs int64  `json:"total_tps_latency_ms" gorm:"bigint;default:0"`
	CreatedAt         int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt         int64  `json:"updated_at" gorm:"bigint"`
}

type PerfMetricSample struct {
	RelayError         *types.NewAPIError
	Timestamp          int64
	ModelName          string
	Group              string
	EntryGroup         string
	Success            bool
	LatencyMs          int64
	TTFTMs             int64
	CompletionTokens   int64
	TPSLatencyMs       int64
	IsTestRequest      bool
	SkipLatencyMetrics bool
}

type PerfModelSummary struct {
	ModelName    string  `json:"model_name"`
	AvgTTFTMs    float64 `json:"avg_ttft_ms"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	SuccessRate  float64 `json:"success_rate"`
	AvgTps       float64 `json:"avg_tps"`
	RequestCount int64   `json:"request_count,omitempty"`
}

type PerfMetricsSummary struct {
	Models []PerfModelSummary `json:"models"`
}

type PerfGroupHealthBucket struct {
	Ts                  int64   `json:"ts"`
	EndTs               int64   `json:"end_ts"`
	RequestCount        int64   `json:"request_count"`
	SuccessCount        int64   `json:"success_count"`
	TestRequestCount    int64   `json:"test_request_count"`
	NonTestRequestCount int64   `json:"non_test_request_count"`
	SuccessRate         float64 `json:"success_rate"`
	AvgTTFTMs           float64 `json:"avg_ttft_ms"`
	AvgLatencyMs        float64 `json:"avg_latency_ms"`
	AvgTps              float64 `json:"avg_tps"`
	Status              string  `json:"status"`
}

type PerfGroupHealth struct {
	Group               string                         `json:"group"`
	Ratio               float64                        `json:"ratio"`
	TimedRatio          *types.GroupTimedRatioSnapshot `json:"timed_ratio,omitempty"`
	IsCombinationGroup  bool                           `json:"is_combination_group"`
	RatioRange          *PerfGroupRatioRange           `json:"ratio_range,omitempty"`
	CombinationMembers  []PerfGroupCombinationMember   `json:"combination_members,omitempty"`
	ProviderCount       int                            `json:"provider_count"`
	ConcurrencyHidden   bool                           `json:"concurrency_hidden,omitempty"`
	ConcurrencyUsed     *int64                         `json:"concurrency_used"`
	ConcurrencyLimit    int64                          `json:"concurrency_limit"`
	BalanceLevel        int                            `json:"balance_level"`
	BalanceAvailable    bool                           `json:"balance_available"`
	HasLuna             bool                           `json:"has_luna"`
	Juice               string                         `json:"juice"`
	JuiceUpdatedTime    int64                          `json:"juice_updated_time"`
	RequestCount        int64                          `json:"request_count"`
	TrafficShare        float64                        `json:"traffic_share"` // Non-test request share over the latest hour of buckets.
	SuccessRate         float64                        `json:"success_rate"`
	AvgTTFTMs           float64                        `json:"avg_ttft_ms"`
	AvgLatencyMs        float64                        `json:"avg_latency_ms"`
	AvgTps              float64                        `json:"avg_tps"`
	RecentRequestCount  int64                          `json:"recent_request_count"`
	RecentSuccessRate   float64                        `json:"recent_success_rate"`
	RecentWindowMinutes int                            `json:"recent_window_minutes"`
	Buckets             []PerfGroupHealthBucket        `json:"buckets"`
}

type PerfGroupRatioRange struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// PerfGroupCombinationMember carries a member's effective ratio and active timed window.
type PerfGroupCombinationMember struct {
	Group      string                         `json:"group"`
	Ratio      float64                        `json:"ratio"`
	TimedRatio *types.GroupTimedRatioSnapshot `json:"timed_ratio,omitempty"`
}

type PerfGroupHealthSummary struct {
	WindowHours     int               `json:"window_hours"`
	IntervalMinutes int               `json:"interval_minutes"`
	BucketCount     int               `json:"bucket_count"`
	SeriesSchema    string            `json:"series_schema,omitempty"`
	Groups          []PerfGroupHealth `json:"groups"`
}

type RankingGroupPerfStat struct {
	Group        string  `json:"group"`
	RequestCount int64   `json:"request_count"`
	SuccessRate  float64 `json:"success_rate"`
	AvgTTFTMs    float64 `json:"avg_ttft_ms"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	AvgTps       float64 `json:"avg_tps"`
}

type GroupModelPerfStat struct {
	Group             string  `json:"group"`
	ModelName         string  `json:"model_name"`
	RequestCount      int64   `json:"request_count"`
	LatencyCount      int64   `json:"latency_count"`
	TotalLatencyMs    int64   `json:"total_latency_ms"`
	TotalTTFTMs       int64   `json:"total_ttft_ms"`
	TTFTCount         int64   `json:"ttft_count"`
	CompletionTokens  int64   `json:"completion_tokens"`
	TotalTPSLatencyMs int64   `json:"total_tps_latency_ms"`
	AvgTTFTMs         float64 `json:"avg_ttft_ms"`
	AvgLatencyMs      float64 `json:"avg_latency_ms"`
	AvgTps            float64 `json:"avg_tps"`
}

type PerformanceSeriesPoint struct {
	Ts           int64   `json:"ts"`
	AvgTTFTMs    float64 `json:"avg_ttft_ms"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	SuccessRate  float64 `json:"success_rate"`
	AvgTps       float64 `json:"avg_tps"`
}

type PerformanceGroup struct {
	Group        string                   `json:"group"`
	AvgTTFTMs    float64                  `json:"avg_ttft_ms"`
	AvgLatencyMs float64                  `json:"avg_latency_ms"`
	SuccessRate  float64                  `json:"success_rate"`
	AvgTps       float64                  `json:"avg_tps"`
	Series       []PerformanceSeriesPoint `json:"series"`
}

type PerformanceMetrics struct {
	ModelName    string             `json:"model_name"`
	SeriesSchema string             `json:"series_schema,omitempty"`
	Summary      *PerfModelSummary  `json:"summary,omitempty"`
	Groups       []PerformanceGroup `json:"groups"`
}

type perfMetricKey struct {
	bucketStart   int64
	bucketSeconds int64
	modelName     string
	group         string
}

type perfGroupHealthMetricKey struct {
	bucketStart   int64
	bucketSeconds int64
	group         string
}

type groupModelPerfKey struct {
	group string
	model string
}

func groupModelPerfKeyFromValues(groupName string, modelName string) groupModelPerfKey {
	groupName = strings.TrimSpace(groupName)
	if groupName == "" {
		groupName = "default"
	}
	return groupModelPerfKey{
		group: strings.TrimSpace(groupName),
		model: strings.TrimSpace(modelName),
	}
}

type perfRecentMetricSample struct {
	Timestamp int64
	perfRecentKey
	Count int64
}

type perfRecentKey struct {
	Group              string
	Success            bool
	IsTestRequest      bool
	IsCombinationEntry bool
}

type perfAccumulator struct {
	requestCount      int64
	successCount      int64
	testRequestCount  int64
	latencyCount      int64
	totalLatencyMs    int64
	totalTTFTMs       int64
	ttftCount         int64
	completionTokens  int64
	totalTPSLatencyMs int64
}

var (
	perfMetricsMu                 sync.Mutex
	pendingPerfMetrics            = make(map[perfMetricKey]perfAccumulator)
	pendingGroupHealthPerfMetrics = make(map[perfGroupHealthMetricKey]perfAccumulator)
	recentPerfMetrics             recentWindow
)

const perfRecentMetricRetentionSeconds = 30 * 60

func RecordPerfMetricSample(sample PerfMetricSample) {
	config := common.GetPerfMetricsConfig()
	if !config.Enabled {
		return
	}
	modelName := strings.TrimSpace(sample.ModelName)
	if modelName == "" {
		return
	}
	group := strings.TrimSpace(sample.Group)
	if group == "" {
		group = "default"
	}
	entryGroup := strings.TrimSpace(sample.EntryGroup)
	if entryGroup == "" {
		entryGroup = group
	}
	if sample.Timestamp <= 0 {
		sample.Timestamp = time.Now().Unix()
	}
	if sample.LatencyMs < 0 {
		sample.LatencyMs = 0
	}
	if sample.TTFTMs < 0 {
		sample.TTFTMs = 0
	}
	if sample.CompletionTokens < 0 {
		sample.CompletionTokens = 0
	}
	if sample.TPSLatencyMs < 0 {
		sample.TPSLatencyMs = 0
	}

	bucketSeconds := config.BucketSeconds
	if bucketSeconds <= 0 {
		bucketSeconds = 3600
	}
	key := perfMetricKey{
		bucketStart:   sample.Timestamp - sample.Timestamp%bucketSeconds,
		bucketSeconds: bucketSeconds,
		modelName:     modelName,
		group:         group,
	}

	acc := perfAccumulator{requestCount: 1}
	if sample.IsTestRequest {
		acc.testRequestCount++
	}
	if sample.Success {
		acc.successCount++
		if !sample.SkipLatencyMetrics {
			acc.latencyCount++
			acc.totalLatencyMs += sample.LatencyMs
			if sample.TTFTMs > 0 {
				acc.totalTTFTMs += sample.TTFTMs
				acc.ttftCount++
			}
			if sample.CompletionTokens > 0 && sample.TPSLatencyMs > 0 {
				acc.completionTokens += sample.CompletionTokens
				acc.totalTPSLatencyMs += sample.TPSLatencyMs
			}
		}
	}

	perfMetricsMu.Lock()
	existing := pendingPerfMetrics[key]
	existing.add(acc)
	pendingPerfMetrics[key] = existing
	recentPerfMetrics.add(sample.Timestamp, perfRecentKey{
		Group:         group,
		Success:       sample.Success,
		IsTestRequest: sample.IsTestRequest,
	})
	if entryGroup != group && ratio_setting.IsGroupCombination(entryGroup) {
		healthKey := perfGroupHealthMetricKey{
			bucketStart:   key.bucketStart,
			bucketSeconds: key.bucketSeconds,
			group:         entryGroup,
		}
		healthAcc := pendingGroupHealthPerfMetrics[healthKey]
		healthAcc.add(acc)
		pendingGroupHealthPerfMetrics[healthKey] = healthAcc
		recentPerfMetrics.add(sample.Timestamp, perfRecentKey{
			Group:              entryGroup,
			Success:            sample.Success,
			IsTestRequest:      sample.IsTestRequest,
			IsCombinationEntry: true,
		})
	}
	perfMetricsMu.Unlock()
}

func FlushPerfMetrics() error { return flushPerfMetrics(context.Background()) }
func flushPerfMetrics(ctx context.Context) error {
	snapshot, groupHealthSnapshot := takePendingPerfMetrics()
	if len(snapshot) == 0 && len(groupHealthSnapshot) == 0 {
		return nil
	}
	if LOG_DB == nil {
		restorePendingPerfMetrics(snapshot, groupHealthSnapshot)
		return errors.New("log database is not initialized")
	}

	now := time.Now().Unix()
	err := LOG_DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for key, acc := range snapshot {
			if acc.requestCount <= 0 {
				continue
			}
			if err := upsertPerfMetricBucket(tx, key, acc, now); err != nil {
				return err
			}
		}
		for key, acc := range groupHealthSnapshot {
			if acc.requestCount <= 0 {
				continue
			}
			if err := upsertPerfGroupHealthMetricBucket(tx, key, acc, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		restorePendingPerfMetrics(snapshot, groupHealthSnapshot)
		return err
	}

	config := common.GetPerfMetricsConfig()
	if config.RetentionDays > 0 && ctx.Err() == nil {
		return cleanupPerfMetrics(ctx, config.RetentionDays)
	}
	return nil
}

func StartPerfMetricsFlushLoop(ctx context.Context) {
	startPerfMetricsFlushLoop(ctx, sleepPerfMetricsFlushInterval)
}

func startPerfMetricsFlushLoop(ctx context.Context, sleep func(context.Context, time.Duration) bool) {
	for {
		if !sleep(ctx, perfMetricsFlushInterval()) {
			return
		}
		if err := flushPerfMetrics(ctx); err != nil {
			common.SysError("failed to flush performance metrics: " + err.Error())
		}
	}
}

func perfMetricsFlushInterval() time.Duration {
	config := common.GetPerfMetricsConfig()
	interval := config.FlushInterval
	if interval <= 0 {
		interval = 5
	}
	return time.Duration(interval) * time.Minute
}

func sleepPerfMetricsFlushInterval(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func CleanupPerfMetrics(retentionDays int) error {
	return cleanupPerfMetrics(context.Background(), retentionDays)
}
func cleanupPerfMetrics(ctx context.Context, retentionDays int) error {
	if LOG_DB == nil || retentionDays <= 0 {
		return nil
	}
	cutoff := time.Now().Add(-time.Duration(retentionDays) * 24 * time.Hour).Unix()
	return LOG_DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("bucket_start < ?", cutoff).Delete(&PerfMetricBucket{}).Error; err != nil {
			return err
		}
		return tx.Where("bucket_start < ?", cutoff).Delete(&PerfGroupHealthMetricBucket{}).Error
	})
}

func ResetPerfMetricsForTest() {
	perfMetricsMu.Lock()
	pendingPerfMetrics = make(map[perfMetricKey]perfAccumulator)
	pendingGroupHealthPerfMetrics = make(map[perfGroupHealthMetricKey]perfAccumulator)
	recentPerfMetrics = recentWindow{}
	perfMetricsMu.Unlock()
}

func takePendingPerfMetrics() (map[perfMetricKey]perfAccumulator, map[perfGroupHealthMetricKey]perfAccumulator) {
	perfMetricsMu.Lock()
	defer perfMetricsMu.Unlock()
	snapshot := pendingPerfMetrics
	groupHealthSnapshot := pendingGroupHealthPerfMetrics
	pendingPerfMetrics = make(map[perfMetricKey]perfAccumulator)
	pendingGroupHealthPerfMetrics = make(map[perfGroupHealthMetricKey]perfAccumulator)
	return snapshot, groupHealthSnapshot
}

func restorePendingPerfMetrics(
	snapshot map[perfMetricKey]perfAccumulator,
	groupHealthSnapshot map[perfGroupHealthMetricKey]perfAccumulator,
) {
	if len(snapshot) == 0 && len(groupHealthSnapshot) == 0 {
		return
	}
	perfMetricsMu.Lock()
	defer perfMetricsMu.Unlock()
	for key, acc := range snapshot {
		existing := pendingPerfMetrics[key]
		existing.add(acc)
		pendingPerfMetrics[key] = existing
	}
	for key, acc := range groupHealthSnapshot {
		existing := pendingGroupHealthPerfMetrics[key]
		existing.add(acc)
		pendingGroupHealthPerfMetrics[key] = existing
	}
}

func snapshotPendingPerfMetrics() map[perfMetricKey]perfAccumulator {
	perfMetricsMu.Lock()
	defer perfMetricsMu.Unlock()
	if len(pendingPerfMetrics) == 0 {
		return nil
	}
	snapshot := make(map[perfMetricKey]perfAccumulator, len(pendingPerfMetrics))
	for key, acc := range pendingPerfMetrics {
		snapshot[key] = acc
	}
	return snapshot
}

func snapshotPendingGroupHealthPerfMetrics() map[perfGroupHealthMetricKey]perfAccumulator {
	perfMetricsMu.Lock()
	defer perfMetricsMu.Unlock()
	if len(pendingGroupHealthPerfMetrics) == 0 {
		return nil
	}
	snapshot := make(map[perfGroupHealthMetricKey]perfAccumulator, len(pendingGroupHealthPerfMetrics))
	for key, acc := range pendingGroupHealthPerfMetrics {
		snapshot[key] = acc
	}
	return snapshot
}

// A second is the smallest boundary used by the 10/20 minute windows.
// Keep distinct counters for tests and combination entries so the bucket
// fallback can include tests without counting them in live success rates.
type recentWindow struct {
	latest int64
	slots  [perfRecentMetricRetentionSeconds + 1]struct {
		timestamp int64
		counts    map[perfRecentKey]int64
	}
}

func (w *recentWindow) add(at int64, key perfRecentKey) {
	if at < 0 || at < w.latest-perfRecentMetricRetentionSeconds {
		return
	}
	w.latest = max(at, w.latest)
	slot := &w.slots[at%int64(len(w.slots))]
	if slot.timestamp != at || slot.counts == nil {
		slot.timestamp = at
		slot.counts = make(map[perfRecentKey]int64)
	}
	slot.counts[key]++
}

func snapshotRecentPerfMetrics() []perfRecentMetricSample {
	perfMetricsMu.Lock()
	defer perfMetricsMu.Unlock()
	var snapshot []perfRecentMetricSample
	cutoff := max(time.Now().Unix(), recentPerfMetrics.latest) - perfRecentMetricRetentionSeconds
	for i := range recentPerfMetrics.slots {
		slot := &recentPerfMetrics.slots[i]
		if slot.timestamp < cutoff {
			continue
		}
		for key, count := range slot.counts {
			snapshot = append(snapshot, perfRecentMetricSample{slot.timestamp, key, count})
		}
	}
	return snapshot
}

type perfRecentWindowAccumulator struct {
	requestCount int64
	successCount int64
}

type perfRecentGroupWindowStats struct {
	TenMinutes    perfRecentWindowAccumulator
	TwentyMinutes perfRecentWindowAccumulator
}

func buildRecentGroupWindowStats(
	samples []perfRecentMetricSample,
	tenMinuteCutoff int64,
	twentyMinuteCutoff int64,
) map[string]perfRecentGroupWindowStats {
	if len(samples) == 0 {
		return nil
	}
	stats := make(map[string]perfRecentGroupWindowStats)
	for _, sample := range samples {
		group := strings.TrimSpace(sample.Group)
		if group == "" {
			group = "default"
		}
		if sample.Timestamp < twentyMinuteCutoff {
			continue
		}
		if sample.IsTestRequest {
			continue
		}
		stat := stats[group]
		stat.TwentyMinutes.requestCount += sample.Count
		if sample.Success {
			stat.TwentyMinutes.successCount += sample.Count
		}
		if sample.Timestamp >= tenMinuteCutoff {
			stat.TenMinutes.requestCount += sample.Count
			if sample.Success {
				stat.TenMinutes.successCount += sample.Count
			}
		}
		stats[group] = stat
	}
	return stats
}

func chooseRecentWindowSummary(stat perfRecentGroupWindowStats) (requestCount int64, successRate float64, windowMinutes int) {
	if stat.TenMinutes.requestCount > 0 {
		return stat.TenMinutes.requestCount, recentWindowSuccessRate(stat.TenMinutes), 10
	}
	if stat.TwentyMinutes.requestCount > 0 {
		return stat.TwentyMinutes.requestCount, recentWindowSuccessRate(stat.TwentyMinutes), 20
	}
	return 0, 0, 20
}

func recentWindowSuccessRate(acc perfRecentWindowAccumulator) float64 {
	if acc.requestCount <= 0 {
		return 0
	}
	return roundFloat(float64(acc.successCount)/float64(acc.requestCount)*100, 2)
}

func upsertPerfMetricBucket(tx *gorm.DB, key perfMetricKey, acc perfAccumulator, now int64) error {
	var bucket PerfMetricBucket
	err := tx.Where(
		"bucket_start = ? AND bucket_seconds = ? AND model_name = ? AND "+perfMetricGroupCol()+" = ?",
		key.bucketStart,
		key.bucketSeconds,
		key.modelName,
		key.group,
	).First(&bucket).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		return tx.Create(&PerfMetricBucket{
			BucketStart:       key.bucketStart,
			BucketSeconds:     key.bucketSeconds,
			ModelName:         key.modelName,
			Group:             key.group,
			RequestCount:      acc.requestCount,
			SuccessCount:      acc.successCount,
			TestRequestCount:  acc.testRequestCount,
			LatencyCount:      acc.latencyCount,
			TotalLatencyMs:    acc.totalLatencyMs,
			TotalTTFTMs:       acc.totalTTFTMs,
			TTFTCount:         acc.ttftCount,
			CompletionTokens:  acc.completionTokens,
			TotalTPSLatencyMs: acc.totalTPSLatencyMs,
			CreatedAt:         now,
			UpdatedAt:         now,
		}).Error
	}
	return tx.Model(&bucket).Updates(map[string]interface{}{
		"request_count":        gorm.Expr("request_count + ?", acc.requestCount),
		"success_count":        gorm.Expr("success_count + ?", acc.successCount),
		"test_request_count":   gorm.Expr("test_request_count + ?", acc.testRequestCount),
		"latency_count":        gorm.Expr("latency_count + ?", acc.latencyCount),
		"total_latency_ms":     gorm.Expr("total_latency_ms + ?", acc.totalLatencyMs),
		"total_ttft_ms":        gorm.Expr("total_ttft_ms + ?", acc.totalTTFTMs),
		"ttft_count":           gorm.Expr("ttft_count + ?", acc.ttftCount),
		"completion_tokens":    gorm.Expr("completion_tokens + ?", acc.completionTokens),
		"total_tps_latency_ms": gorm.Expr("total_tps_latency_ms + ?", acc.totalTPSLatencyMs),
		"updated_at":           now,
	}).Error
}

func upsertPerfGroupHealthMetricBucket(tx *gorm.DB, key perfGroupHealthMetricKey, acc perfAccumulator, now int64) error {
	var bucket PerfGroupHealthMetricBucket
	err := tx.Where(
		"bucket_start = ? AND bucket_seconds = ? AND "+perfMetricGroupCol()+" = ?",
		key.bucketStart,
		key.bucketSeconds,
		key.group,
	).First(&bucket).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		return tx.Create(&PerfGroupHealthMetricBucket{
			BucketStart:       key.bucketStart,
			BucketSeconds:     key.bucketSeconds,
			Group:             key.group,
			RequestCount:      acc.requestCount,
			SuccessCount:      acc.successCount,
			TestRequestCount:  acc.testRequestCount,
			LatencyCount:      acc.latencyCount,
			TotalLatencyMs:    acc.totalLatencyMs,
			TotalTTFTMs:       acc.totalTTFTMs,
			TTFTCount:         acc.ttftCount,
			CompletionTokens:  acc.completionTokens,
			TotalTPSLatencyMs: acc.totalTPSLatencyMs,
			CreatedAt:         now,
			UpdatedAt:         now,
		}).Error
	}
	return tx.Model(&bucket).Updates(map[string]interface{}{
		"request_count":        gorm.Expr("request_count + ?", acc.requestCount),
		"success_count":        gorm.Expr("success_count + ?", acc.successCount),
		"test_request_count":   gorm.Expr("test_request_count + ?", acc.testRequestCount),
		"latency_count":        gorm.Expr("latency_count + ?", acc.latencyCount),
		"total_latency_ms":     gorm.Expr("total_latency_ms + ?", acc.totalLatencyMs),
		"total_ttft_ms":        gorm.Expr("total_ttft_ms + ?", acc.totalTTFTMs),
		"ttft_count":           gorm.Expr("ttft_count + ?", acc.ttftCount),
		"completion_tokens":    gorm.Expr("completion_tokens + ?", acc.completionTokens),
		"total_tps_latency_ms": gorm.Expr("total_tps_latency_ms + ?", acc.totalTPSLatencyMs),
		"updated_at":           now,
	}).Error
}

type perfMetricAggregateRow struct {
	ModelName         string
	Group             string `gorm:"column:group_name"`
	BucketStart       int64
	BucketSeconds     int64
	RequestCount      int64
	SuccessCount      int64
	TestRequestCount  int64
	LatencyCount      int64
	TotalLatencyMs    int64
	TotalTTFTMs       int64
	TTFTCount         int64
	CompletionTokens  int64
	TotalTPSLatencyMs int64
}

func pendingPerfMetricRows(startTimestamp int64, modelName string) []perfMetricAggregateRow {
	modelName = strings.TrimSpace(modelName)
	pending := snapshotPendingPerfMetrics()
	if len(pending) == 0 {
		return nil
	}
	rows := make([]perfMetricAggregateRow, 0)
	for key, acc := range pending {
		if key.bucketStart < startTimestamp || key.modelName != modelName {
			continue
		}
		rows = append(rows, perfMetricAggregateRow{
			ModelName:         key.modelName,
			Group:             key.group,
			BucketStart:       key.bucketStart,
			BucketSeconds:     key.bucketSeconds,
			RequestCount:      acc.requestCount,
			SuccessCount:      acc.successCount,
			TestRequestCount:  acc.testRequestCount,
			LatencyCount:      acc.latencyCount,
			TotalLatencyMs:    acc.totalLatencyMs,
			TotalTTFTMs:       acc.totalTTFTMs,
			TTFTCount:         acc.ttftCount,
			CompletionTokens:  acc.completionTokens,
			TotalTPSLatencyMs: acc.totalTPSLatencyMs,
		})
	}
	return rows
}

func GetPerfMetricsSummary(hours int, limit int) (PerfMetricsSummary, error) {
	startTimestamp := time.Now().Add(-time.Duration(hours) * time.Hour).Unix()
	if limit <= 0 {
		limit = defaultPerfMetricsLimit
	}

	var rows []perfMetricAggregateRow
	err := LOG_DB.Model(&PerfMetricBucket{}).
		Select(`model_name,
			SUM(request_count) AS request_count,
			SUM(success_count) AS success_count,
			SUM(test_request_count) AS test_request_count,
			SUM(latency_count) AS latency_count,
			SUM(total_latency_ms) AS total_latency_ms,
			SUM(total_ttft_ms) AS total_ttft_ms,
			SUM(ttft_count) AS ttft_count,
			SUM(completion_tokens) AS completion_tokens,
			SUM(total_tps_latency_ms) AS total_tps_latency_ms`).
		Where("bucket_start >= ?", startTimestamp).
		Where("model_name <> ''").
		Group("model_name").
		Scan(&rows).Error
	if err != nil {
		return PerfMetricsSummary{}, err
	}

	aggregates := make(map[string]perfAccumulator, len(rows))
	for _, row := range rows {
		acc := accumulatorFromRow(row)
		existing := aggregates[row.ModelName]
		existing.add(acc)
		aggregates[row.ModelName] = existing
	}
	for key, acc := range snapshotPendingPerfMetrics() {
		if key.bucketStart < startTimestamp || strings.TrimSpace(key.modelName) == "" {
			continue
		}
		existing := aggregates[key.modelName]
		existing.add(acc)
		aggregates[key.modelName] = existing
	}

	models := make([]PerfModelSummary, 0, len(aggregates))
	for modelName, acc := range aggregates {
		models = append(models, acc.modelSummary(modelName))
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].RequestCount == models[j].RequestCount {
			return models[i].ModelName < models[j].ModelName
		}
		return models[i].RequestCount > models[j].RequestCount
	})
	if limit > 0 && len(models) > limit {
		models = models[:limit]
	}

	return PerfMetricsSummary{Models: models}, nil
}

func GetPerfGroupHealthSummary(hours int, intervalMinutes int) (PerfGroupHealthSummary, error) {
	if hours <= 0 {
		hours = 24
	}
	if intervalMinutes <= 0 {
		intervalMinutes = 10
	}
	intervalSeconds := int64(intervalMinutes * 60)
	bucketCount := hours * 60 / intervalMinutes
	if bucketCount <= 0 {
		bucketCount = 1
	}
	now := time.Now().Unix()
	endBucketStart := now - now%intervalSeconds
	startBucket := endBucketStart - int64(bucketCount-1)*intervalSeconds
	endExclusive := endBucketStart + intervalSeconds
	recentSamples := snapshotRecentPerfMetrics()
	recentStats := buildRecentGroupWindowStats(
		recentSamples,
		now-10*60,
		now-20*60,
	)

	type groupedAccumulator struct {
		total  perfAccumulator
		series map[int64]*perfAccumulator
	}

	groups := make(map[string]*groupedAccumulator)
	combinations := ratio_setting.GetGroupCombinationsCopy()
	memberGroups := make(map[string]bool)
	for _, members := range combinations {
		for _, member := range members {
			memberGroups[member.Group] = true
		}
	}
	enabledGroups := setting.GetUserUsableGroupsCopy()
	skippedGroups := operation_setting.ParseAutoTestChannelSkipGroups(operation_setting.GetMonitorSetting().AutoTestChannelSkipGroups)
	isEnabledGroup := func(groupName string) bool {
		groupName = strings.TrimSpace(groupName)
		if groupName == "" {
			groupName = "default"
		}
		_, ok := enabledGroups[groupName]
		return ok
	}
	shouldShowGroup := func(groupName string) bool {
		groupName = strings.TrimSpace(groupName)
		if groupName == "" {
			groupName = "default"
		}
		if !isEnabledGroup(groupName) {
			return false
		}
		_, skipped := skippedGroups[groupName]
		return !skipped
	}
	ensureGroup := func(groupName string) *groupedAccumulator {
		groupName = strings.TrimSpace(groupName)
		if groupName == "" {
			groupName = "default"
		}
		group := groups[groupName]
		if group == nil {
			group = &groupedAccumulator{series: make(map[int64]*perfAccumulator)}
			groups[groupName] = group
		}
		return group
	}

	for groupName := range ratio_setting.GetGroupRatioCopy() {
		if !shouldShowGroup(groupName) {
			continue
		}
		ensureGroup(groupName)
	}

	var rows []perfMetricAggregateRow
	groupCol := perfMetricGroupCol()
	err := LOG_DB.Model(&PerfMetricBucket{}).
		Select(`bucket_start,
			bucket_seconds,
			`+groupCol+` AS group_name,
			SUM(request_count) AS request_count,
			SUM(success_count) AS success_count,
			SUM(test_request_count) AS test_request_count,
			SUM(latency_count) AS latency_count,
			SUM(total_latency_ms) AS total_latency_ms,
			SUM(total_ttft_ms) AS total_ttft_ms,
			SUM(ttft_count) AS ttft_count,
			SUM(completion_tokens) AS completion_tokens,
			SUM(total_tps_latency_ms) AS total_tps_latency_ms`).
		Where("bucket_start >= ?", startBucket).
		Where("bucket_start < ?", endExclusive).
		Group("bucket_start, bucket_seconds, " + groupCol).
		Order("bucket_start ASC").
		Scan(&rows).Error
	if err != nil {
		return PerfGroupHealthSummary{}, err
	}
	var entryRows []perfMetricAggregateRow
	err = LOG_DB.Model(&PerfGroupHealthMetricBucket{}).
		Select(`bucket_start,
			bucket_seconds,
			`+groupCol+` AS group_name,
			SUM(request_count) AS request_count,
			SUM(success_count) AS success_count,
			SUM(test_request_count) AS test_request_count,
			SUM(latency_count) AS latency_count,
			SUM(total_latency_ms) AS total_latency_ms,
			SUM(total_ttft_ms) AS total_ttft_ms,
			SUM(ttft_count) AS ttft_count,
			SUM(completion_tokens) AS completion_tokens,
			SUM(total_tps_latency_ms) AS total_tps_latency_ms`).
		Where("bucket_start >= ?", startBucket).
		Where("bucket_start < ?", endExclusive).
		Group("bucket_start, bucket_seconds, " + groupCol).
		Order("bucket_start ASC").
		Scan(&entryRows).Error
	if err != nil {
		return PerfGroupHealthSummary{}, err
	}
	for key, acc := range snapshotPendingPerfMetrics() {
		if key.bucketStart < startBucket || key.bucketStart >= endExclusive {
			continue
		}
		rows = append(rows, perfMetricAggregateRow{
			Group:             key.group,
			BucketStart:       key.bucketStart,
			BucketSeconds:     key.bucketSeconds,
			RequestCount:      acc.requestCount,
			SuccessCount:      acc.successCount,
			TestRequestCount:  acc.testRequestCount,
			LatencyCount:      acc.latencyCount,
			TotalLatencyMs:    acc.totalLatencyMs,
			TotalTTFTMs:       acc.totalTTFTMs,
			TTFTCount:         acc.ttftCount,
			CompletionTokens:  acc.completionTokens,
			TotalTPSLatencyMs: acc.totalTPSLatencyMs,
		})
	}
	for key, acc := range snapshotPendingGroupHealthPerfMetrics() {
		if key.bucketStart < startBucket || key.bucketStart >= endExclusive {
			continue
		}
		entryRows = append(entryRows, perfMetricAggregateRow{
			Group:             key.group,
			BucketStart:       key.bucketStart,
			BucketSeconds:     key.bucketSeconds,
			RequestCount:      acc.requestCount,
			SuccessCount:      acc.successCount,
			TestRequestCount:  acc.testRequestCount,
			LatencyCount:      acc.latencyCount,
			TotalLatencyMs:    acc.totalLatencyMs,
			TotalTTFTMs:       acc.totalTTFTMs,
			TTFTCount:         acc.ttftCount,
			CompletionTokens:  acc.completionTokens,
			TotalTPSLatencyMs: acc.totalTPSLatencyMs,
		})
	}
	for _, row := range entryRows {
		// Member-based combinations are derived below. Their entry metrics
		// must not also count as physical traffic, including self-members.
		if _, memberBased := combinations[normalizePerfMetricGroupName(row.Group)]; !memberBased {
			rows = append(rows, row)
		}
	}

	for _, row := range rows {
		bucketTs := row.BucketStart - row.BucketStart%intervalSeconds
		if bucketTs < startBucket || bucketTs >= endExclusive {
			continue
		}
		if !shouldShowGroup(row.Group) && !memberGroups[normalizePerfMetricGroupName(row.Group)] {
			continue
		}
		groupName := normalizePerfMetricGroupName(row.Group)
		group := ensureGroup(groupName)
		acc := accumulatorFromRow(row)
		group.total.add(acc)
		bucket := group.series[bucketTs]
		if bucket == nil {
			bucket = &perfAccumulator{}
			group.series[bucketTs] = bucket
		}
		bucket.add(acc)
	}

	for groupName, acc := range currentGroupHealthBucketFallbacks(recentSamples, endBucketStart, endExclusive) {
		if acc.requestCount <= 0 || (!shouldShowGroup(groupName) && !memberGroups[groupName]) {
			continue
		}
		group := ensureGroup(groupName)
		if bucket := group.series[endBucketStart]; bucket != nil && bucket.requestCount > 0 {
			continue
		}
		group.series[endBucketStart] = &acc
	}

	// Capture physical traffic before creating virtual combination views.
	// Hidden members still contribute, and shared members are counted once.
	trafficBucketCount := (int64(3600) + intervalSeconds - 1) / intervalSeconds
	trafficStart := endExclusive - trafficBucketCount*intervalSeconds
	trafficCounts := make(map[string]int64, len(groups))
	for groupName, group := range groups {
		for ts, acc := range group.series {
			if ts >= trafficStart {
				trafficCounts[groupName] += max(int64(0), acc.requestCount-acc.testRequestCount)
			}
		}
	}

	// Member-based combinations are virtual views of all member traffic.
	// Replace entry metrics rather than adding them: those requests already
	// appear in the selected member's metrics. Legacy channel routes keep
	// their entry metrics because they do not define member groups.
	if recentStats == nil {
		recentStats = make(map[string]perfRecentGroupWindowStats)
	}
	for combinationName, members := range combinations {
		combined := &groupedAccumulator{series: make(map[int64]*perfAccumulator)}
		var recent perfRecentGroupWindowStats
		seen := make(map[string]bool)
		for _, member := range members {
			if seen[member.Group] {
				continue
			}
			seen[member.Group] = true
			if source := groups[member.Group]; source != nil {
				combined.total.add(source.total)
				for ts, acc := range source.series {
					if combined.series[ts] == nil {
						combined.series[ts] = &perfAccumulator{}
					}
					combined.series[ts].add(*acc)
				}
			}
			stat := recentStats[member.Group]
			recent.TenMinutes.requestCount += stat.TenMinutes.requestCount
			recent.TenMinutes.successCount += stat.TenMinutes.successCount
			recent.TwentyMinutes.requestCount += stat.TwentyMinutes.requestCount
			recent.TwentyMinutes.successCount += stat.TwentyMinutes.successCount
		}
		groups[combinationName] = combined
		recentStats[combinationName] = recent
	}

	channels, err := perfGroupChannels()
	if err != nil {
		return PerfGroupHealthSummary{}, err
	}
	providerStats, err := groupProviderStats(channels)
	if err != nil {
		return PerfGroupHealthSummary{}, err
	}
	juiceStats := groupJuiceStats(channels)
	for groupName := range providerStats {
		if !shouldShowGroup(groupName) {
			continue
		}
		ensureGroup(groupName)
	}

	ratios := ratio_setting.GetGroupRatioCopy()
	ratioNow := time.Now()
	// Only resolve configured groups so unknown names don't trigger "group ratio not found" logs.
	resolveTimed := func(name string) *types.GroupTimedRatioSnapshot {
		if _, ok := ratios[name]; !ok {
			return nil
		}
		return ratio_setting.ResolveGroupRatioAt("", name, ratioNow).TimedRatio
	}
	groupNames := make([]string, 0, len(groups))
	for groupName := range groups {
		if !shouldShowGroup(groupName) {
			continue
		}
		groupNames = append(groupNames, groupName)
	}
	sort.Strings(groupNames)

	resultGroups := make([]PerfGroupHealth, 0, len(groupNames))
	for _, groupName := range groupNames {
		stats := providerStats[groupName]
		if stats.ProviderCount <= 0 {
			continue
		}
		group := groups[groupName]
		avgLatencyMs, avgTTFTMs, successRate, avgTps := group.total.summary()
		ratio, ok := ratios[groupName]
		if !ok {
			ratio = 1
		}
		isCombination := ratio_setting.IsGroupCombination(groupName)
		var ratioRange *PerfGroupRatioRange
		var combinationMembers []PerfGroupCombinationMember
		if isCombination {
			ratioRange = &PerfGroupRatioRange{Min: ratio, Max: ratio}
			members, _ := ratio_setting.GetGroupCombinationMembers(groupName)
			for index, member := range members {
				memberRatio, exists := ratios[member.Group]
				if !exists {
					memberRatio = 1
				}
				memberTimed := resolveTimed(member.Group)
				if memberTimed != nil {
					memberRatio = memberTimed.Ratio
				}
				combinationMembers = append(combinationMembers, PerfGroupCombinationMember{
					Group:      member.Group,
					Ratio:      memberRatio,
					TimedRatio: memberTimed,
				})
				if index == 0 || memberRatio < ratioRange.Min {
					ratioRange.Min = memberRatio
				}
				if index == 0 || memberRatio > ratioRange.Max {
					ratioRange.Max = memberRatio
				}
			}
		}
		recentRequestCount, recentSuccessRate, recentWindowMinutes := chooseRecentWindowSummary(
			recentStats[groupName],
		)

		buckets := make([]PerfGroupHealthBucket, 0, bucketCount)
		for i := 0; i < bucketCount; i++ {
			bucketTs := startBucket + int64(i)*intervalSeconds
			acc := group.series[bucketTs]
			if acc == nil {
				buckets = append(buckets, PerfGroupHealthBucket{
					Ts:     bucketTs,
					EndTs:  bucketTs + intervalSeconds,
					Status: "empty",
				})
				continue
			}
			bucketLatencyMs, bucketTTFTMs, bucketSuccessRate, bucketTps := acc.summary()
			nonTestRequestCount := acc.requestCount - acc.testRequestCount
			if nonTestRequestCount < 0 {
				nonTestRequestCount = 0
			}
			buckets = append(buckets, PerfGroupHealthBucket{
				Ts:                  bucketTs,
				EndTs:               bucketTs + intervalSeconds,
				RequestCount:        acc.requestCount,
				SuccessCount:        acc.successCount,
				TestRequestCount:    acc.testRequestCount,
				NonTestRequestCount: nonTestRequestCount,
				SuccessRate:         bucketSuccessRate,
				AvgTTFTMs:           bucketTTFTMs,
				AvgLatencyMs:        bucketLatencyMs,
				AvgTps:              bucketTps,
				Status:              perfGroupHealthStatus(acc.requestCount, bucketSuccessRate),
			})
		}

		var timedRatio *types.GroupTimedRatioSnapshot
		if !isCombination {
			timedRatio = resolveTimed(groupName)
		}
		resultGroups = append(resultGroups, PerfGroupHealth{
			Group:               groupName,
			Ratio:               ratio,
			TimedRatio:          timedRatio,
			CombinationMembers:  combinationMembers,
			IsCombinationGroup:  isCombination,
			RatioRange:          ratioRange,
			ProviderCount:       stats.ProviderCount,
			BalanceLevel:        perfGroupBalanceLevel(stats.MinBalance),
			BalanceAvailable:    stats.BalanceAvailable,
			HasLuna:             stats.HasLuna,
			Juice:               juiceStats[groupName].Juice,
			JuiceUpdatedTime:    juiceStats[groupName].UpdatedTime,
			RequestCount:        group.total.requestCount,
			SuccessRate:         successRate,
			AvgTTFTMs:           avgTTFTMs,
			AvgLatencyMs:        avgLatencyMs,
			AvgTps:              avgTps,
			RecentRequestCount:  recentRequestCount,
			RecentSuccessRate:   recentSuccessRate,
			RecentWindowMinutes: recentWindowMinutes,
			Buckets:             buckets,
		})
	}
	applyPerfGroupTrafficShares(resultGroups, trafficCounts)
	applyPerfGroupConcurrency(resultGroups, channels)
	sort.SliceStable(resultGroups, func(i, j int) bool {
		leftRequests := resultGroups[i].RecentRequestCount
		rightRequests := resultGroups[j].RecentRequestCount
		if leftRequests != rightRequests {
			if leftRequests == 0 {
				return false
			}
			if rightRequests == 0 {
				return true
			}
		}
		if resultGroups[i].RecentSuccessRate != resultGroups[j].RecentSuccessRate {
			return resultGroups[i].RecentSuccessRate > resultGroups[j].RecentSuccessRate
		}
		if resultGroups[i].Ratio != resultGroups[j].Ratio {
			return resultGroups[i].Ratio < resultGroups[j].Ratio
		}
		if resultGroups[i].ProviderCount != resultGroups[j].ProviderCount {
			return resultGroups[i].ProviderCount > resultGroups[j].ProviderCount
		}
		return resultGroups[i].Group < resultGroups[j].Group
	})

	return PerfGroupHealthSummary{
		WindowHours:     hours,
		IntervalMinutes: intervalMinutes,
		BucketCount:     bucketCount,
		SeriesSchema:    common.GetPerfMetricsConfig().BucketTime,
		Groups:          resultGroups,
	}, nil
}

func (group *PerfGroupHealth) sourceGroups() []string {
	if len(group.CombinationMembers) == 0 {
		return []string{group.Group}
	}
	sources := make([]string, 0, len(group.CombinationMembers))
	for _, member := range group.CombinationMembers {
		sources = append(sources, member.Group)
	}
	return sources
}

func applyPerfGroupTrafficShares(groups []PerfGroupHealth, trafficCounts map[string]int64) {
	countedGroups := make(map[string]bool)
	counts := make([]int64, len(groups))
	var total int64
	for i, group := range groups {
		for _, source := range group.sourceGroups() {
			counts[i] += trafficCounts[source]
			if !countedGroups[source] {
				total += trafficCounts[source]
				countedGroups[source] = true
			}
		}
	}
	if total <= 0 {
		return
	}
	for i := range groups {
		groups[i].TrafficShare = float64(counts[i]) / float64(total) * 100
	}
}

type GroupProviderStats struct {
	ProviderCount    int
	MinBalance       float64
	BalanceAvailable bool
	HasLuna          bool
}

type groupProviderBalance struct {
	balance   float64
	available bool
	hasLuna   bool
}

type GroupJuiceStats struct {
	Juice       string
	UpdatedTime int64
}

func perfGroupChannels() ([]Channel, error) {
	var channels []Channel
	err := DB.Where("status = ?", common.ChannelStatusEnabled).Find(&channels).Error
	return channels, err
}

func GetGroupJuiceStats() (map[string]GroupJuiceStats, error) {
	channels, err := perfGroupChannels()
	if err != nil {
		return nil, err
	}
	return groupJuiceStats(channels), nil
}

func groupJuiceStats(channels []Channel) map[string]GroupJuiceStats {
	stats := make(map[string]GroupJuiceStats)
	values := make(map[string]*big.Rat)
	channelStats := make(map[int]GroupJuiceStats, len(channels))
	for _, channel := range channels {
		if !channel.SupportsMappedModel(JuiceTestModel) {
			continue
		}
		juice := strings.TrimSpace(channel.Juice)
		if channel.JuiceUpdatedTime <= 0 || !isValidJuiceDecimalString(juice) {
			continue
		}
		value, ok := new(big.Rat).SetString(juice)
		if !ok {
			continue
		}
		channelStats[channel.Id] = GroupJuiceStats{
			Juice:       juice,
			UpdatedTime: channel.JuiceUpdatedTime,
		}
		groups := channel.GetGroups()
		if len(groups) == 0 {
			groups = []string{"default"}
		}
		for _, groupName := range groups {
			groupName = normalizePerfMetricGroupName(groupName)
			stat := stats[groupName]
			if current, exists := values[groupName]; !exists || value.Cmp(current) < 0 {
				values[groupName] = new(big.Rat).Set(value)
				stat.Juice = juice
			}
			if stat.UpdatedTime == 0 || (channel.JuiceUpdatedTime > 0 && channel.JuiceUpdatedTime < stat.UpdatedTime) {
				stat.UpdatedTime = channel.JuiceUpdatedTime
			}
			stats[groupName] = stat
		}
	}
	mergeJuiceStat := func(groupName string, candidate GroupJuiceStats) {
		value, ok := new(big.Rat).SetString(candidate.Juice)
		if !ok {
			return
		}
		stat := stats[groupName]
		if current, exists := values[groupName]; !exists || value.Cmp(current) < 0 {
			values[groupName] = new(big.Rat).Set(value)
			stat.Juice = candidate.Juice
		}
		if stat.UpdatedTime == 0 || (candidate.UpdatedTime > 0 && candidate.UpdatedTime < stat.UpdatedTime) {
			stat.UpdatedTime = candidate.UpdatedTime
		}
		stats[groupName] = stat
	}
	for combinationGroup, members := range ratio_setting.GetGroupCombinationsCopy() {
		for _, member := range members {
			if member.Group == combinationGroup {
				continue
			}
			if stat, ok := stats[member.Group]; ok {
				mergeJuiceStat(combinationGroup, stat)
			}
		}
	}
	for combinationGroup, routes := range ratio_setting.GetLegacyGroupCombinationsCopy() {
		seenChannelIDs := make(map[int]struct{}, len(routes))
		for _, channelID := range routes {
			if _, seen := seenChannelIDs[channelID]; seen {
				continue
			}
			seenChannelIDs[channelID] = struct{}{}
			if stat, ok := channelStats[channelID]; ok {
				mergeJuiceStat(combinationGroup, stat)
			}
		}
	}
	return stats
}

func isValidJuiceDecimalString(value string) bool {
	if value == "" {
		return false
	}
	dotSeen := false
	digitSeen := false
	for index := 0; index < len(value); index++ {
		character := value[index]
		if character >= '0' && character <= '9' {
			digitSeen = true
			continue
		}
		if character == '.' && !dotSeen && index > 0 && index+1 < len(value) {
			dotSeen = true
			continue
		}
		if character < '0' || character > '9' {
			return false
		}
	}
	return digitSeen
}

func perfGroupBalanceLevel(balance float64) int {
	if balance < 3 {
		return 0
	}
	if balance < 6 {
		return 1
	}
	return 2
}

func perfGroupRecentSuccessRate(buckets []PerfGroupHealthBucket, hours int, intervalMinutes int) (float64, int64) {
	if hours <= 0 {
		hours = 2
	}
	if intervalMinutes <= 0 {
		intervalMinutes = 10
	}
	bucketCount := hours * 60 / intervalMinutes
	if bucketCount <= 0 {
		bucketCount = 1
	}
	if bucketCount > len(buckets) {
		bucketCount = len(buckets)
	}
	var requests int64
	var successes int64
	for _, bucket := range buckets[len(buckets)-bucketCount:] {
		requests += bucket.RequestCount
		successes += bucket.SuccessCount
	}
	if requests == 0 {
		return 0, 0
	}
	return roundFloat(float64(successes)/float64(requests)*100, 2), requests
}

func currentGroupHealthBucketFallbacks(samples []perfRecentMetricSample, bucketStart int64, bucketEnd int64) map[string]perfAccumulator {
	if len(samples) == 0 || bucketEnd <= bucketStart {
		return nil
	}
	fallbacks := make(map[string]perfAccumulator)
	combinations := ratio_setting.GetGroupCombinationsCopy()
	for _, sample := range samples {
		if sample.Timestamp < bucketStart || sample.Timestamp >= bucketEnd {
			continue
		}
		groupName := normalizePerfMetricGroupName(sample.Group)
		if _, memberBased := combinations[groupName]; sample.IsCombinationEntry && memberBased {
			continue
		}
		acc := fallbacks[groupName]
		acc.requestCount += sample.Count
		if sample.Success {
			acc.successCount += sample.Count
		}
		if sample.IsTestRequest {
			acc.testRequestCount += sample.Count
		}
		fallbacks[groupName] = acc
	}
	return fallbacks
}

func normalizePerfMetricGroupName(groupName string) string {
	groupName = strings.TrimSpace(groupName)
	if groupName == "" {
		return "default"
	}
	return groupName
}

func GetGroupProviderCounts() (map[string]int, error) {
	stats, err := GetGroupProviderStats()
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(stats))
	for groupName, stat := range stats {
		counts[groupName] = stat.ProviderCount
	}
	return counts, nil
}

func GetGroupProviderStats() (map[string]GroupProviderStats, error) {
	channels, err := perfGroupChannels()
	if err != nil {
		return nil, err
	}
	return groupProviderStats(channels)
}

func groupProviderStats(channels []Channel) (map[string]GroupProviderStats, error) {
	providerIDs := make([]int, 0)
	providerIDSet := make(map[int]struct{})
	for _, channel := range channels {
		if channel.ProviderID <= 0 {
			continue
		}
		if _, ok := providerIDSet[channel.ProviderID]; ok {
			continue
		}
		providerIDSet[channel.ProviderID] = struct{}{}
		providerIDs = append(providerIDs, channel.ProviderID)
	}

	type providerBalanceState struct {
		balance     float64
		updatedTime int64
	}
	providerBalances := make(map[int]providerBalanceState, len(providerIDs))
	if len(providerIDs) > 0 {
		var providers []ChannelProvider
		if err := DB.Select("id", "balance", "balance_updated_time").Where("id IN ?", providerIDs).Find(&providers).Error; err != nil {
			return nil, err
		}
		for _, provider := range providers {
			providerBalances[provider.Id] = providerBalanceState{
				balance:     provider.Balance,
				updatedTime: provider.BalanceUpdatedTime,
			}
		}
	}

	groupProviders := make(map[string]map[string]groupProviderBalance)
	channelProviderKeys := make(map[int]string, len(channels))
	channelProviderBalances := make(map[int]groupProviderBalance, len(channels))
	for _, channel := range channels {
		groups := channel.GetGroups()
		if len(groups) == 0 {
			groups = []string{"default"}
		}
		providerKey := fmt.Sprintf("channel:%d", channel.Id)
		balance := channel.Balance
		balanceUpdatedTime := channel.BalanceUpdatedTime
		if channel.ProviderID > 0 {
			providerKey = fmt.Sprintf("provider:%d", channel.ProviderID)
			if providerBalance, ok := providerBalances[channel.ProviderID]; ok {
				balance = providerBalance.balance
				balanceUpdatedTime = providerBalance.updatedTime
			} else {
				balanceUpdatedTime = 0
			}
		}
		balanceAvailable := balance > 0 && balanceUpdatedTime > 0 && !math.IsNaN(balance) && !math.IsInf(balance, 0)
		hasLuna := channel.SupportsMappedModel(groupHealthLunaModel)
		channelProviderKeys[channel.Id] = providerKey
		channelProviderBalances[channel.Id] = groupProviderBalance{
			balance:   balance,
			available: balanceAvailable,
			hasLuna:   hasLuna,
		}
		for _, groupName := range groups {
			groupName = strings.TrimSpace(groupName)
			if groupName == "" {
				groupName = "default"
			}
			providers := groupProviders[groupName]
			if providers == nil {
				providers = make(map[string]groupProviderBalance)
				groupProviders[groupName] = providers
			}
			existing, ok := providers[providerKey]
			if !ok {
				providers[providerKey] = groupProviderBalance{
					balance:   balance,
					available: balanceAvailable,
					hasLuna:   hasLuna,
				}
				continue
			}
			if balance < existing.balance {
				existing.balance = balance
			}
			existing.available = existing.available && balanceAvailable
			existing.hasLuna = existing.hasLuna || hasLuna
			providers[providerKey] = existing
		}
	}

	mergeProvider := func(groupName string, providerKey string, provider groupProviderBalance) {
		providers := groupProviders[groupName]
		if providers == nil {
			providers = make(map[string]groupProviderBalance)
			groupProviders[groupName] = providers
		}
		existing, ok := providers[providerKey]
		if !ok {
			providers[providerKey] = provider
			return
		}
		if provider.balance < existing.balance {
			existing.balance = provider.balance
		}
		existing.available = existing.available && provider.available
		existing.hasLuna = existing.hasLuna || provider.hasLuna
		providers[providerKey] = existing
	}
	for combinationGroup, members := range ratio_setting.GetGroupCombinationsCopy() {
		for _, member := range members {
			if member.Group == combinationGroup {
				continue
			}
			for providerKey, provider := range groupProviders[member.Group] {
				mergeProvider(combinationGroup, providerKey, provider)
			}
		}
	}
	for combinationGroup, routes := range ratio_setting.GetLegacyGroupCombinationsCopy() {
		seenChannelIDs := make(map[int]struct{}, len(routes))
		for _, channelID := range routes {
			if _, seen := seenChannelIDs[channelID]; seen {
				continue
			}
			seenChannelIDs[channelID] = struct{}{}
			provider, ok := channelProviderBalances[channelID]
			if !ok {
				continue
			}
			mergeProvider(combinationGroup, channelProviderKeys[channelID], provider)
		}
	}

	stats := make(map[string]GroupProviderStats, len(groupProviders))
	for groupName, providers := range groupProviders {
		stat := GroupProviderStats{
			ProviderCount:    len(providers),
			BalanceAvailable: true,
		}
		first := true
		for _, provider := range providers {
			if first || provider.balance < stat.MinBalance {
				stat.MinBalance = provider.balance
				first = false
			}
			if !provider.available {
				stat.BalanceAvailable = false
			}
			if provider.hasLuna {
				stat.HasLuna = true
			}
		}
		stats[groupName] = stat
	}
	return stats, nil
}

func GetRankingGroupPerfStats(startTime int64, endTime int64) ([]RankingGroupPerfStat, error) {
	aggregates := make(map[string]perfAccumulator)
	if LOG_DB != nil {
		var rows []perfMetricAggregateRow
		groupExpr := fmt.Sprintf("COALESCE(NULLIF(%s, ''), 'default')", perfMetricGroupCol())
		query := LOG_DB.Model(&PerfMetricBucket{}).
			Select(groupExpr + ` AS group_name,
				SUM(request_count) AS request_count,
				SUM(success_count) AS success_count,
				SUM(test_request_count) AS test_request_count,
				SUM(latency_count) AS latency_count,
				SUM(total_latency_ms) AS total_latency_ms,
				SUM(total_ttft_ms) AS total_ttft_ms,
				SUM(ttft_count) AS ttft_count,
				SUM(completion_tokens) AS completion_tokens,
				SUM(total_tps_latency_ms) AS total_tps_latency_ms`).
			Group(groupExpr)
		if startTime > 0 {
			query = query.Where("bucket_start >= ?", startTime)
		}
		if endTime > 0 {
			query = query.Where("bucket_start <= ?", endTime)
		}
		if err := query.Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			groupName := normalizeRankingGroupName(row.Group)
			existing := aggregates[groupName]
			existing.add(accumulatorFromRow(row))
			aggregates[groupName] = existing
		}
	}

	for key, acc := range snapshotPendingPerfMetrics() {
		if startTime > 0 && key.bucketStart < startTime {
			continue
		}
		if endTime > 0 && key.bucketStart > endTime {
			continue
		}
		groupName := normalizeRankingGroupName(key.group)
		existing := aggregates[groupName]
		existing.add(acc)
		aggregates[groupName] = existing
	}

	groups := make([]string, 0, len(aggregates))
	for group := range aggregates {
		groups = append(groups, group)
	}
	sort.Strings(groups)

	stats := make([]RankingGroupPerfStat, 0, len(groups))
	for _, group := range groups {
		acc := aggregates[group]
		avgLatencyMs, avgTTFTMs, successRate, avgTps := acc.summary()
		stats = append(stats, RankingGroupPerfStat{
			Group:        group,
			RequestCount: acc.requestCount,
			SuccessRate:  successRate,
			AvgTTFTMs:    avgTTFTMs,
			AvgLatencyMs: avgLatencyMs,
			AvgTps:       avgTps,
		})
	}
	return stats, nil
}

func GetGroupModelPerfStats(startTime int64, endTime int64) ([]GroupModelPerfStat, error) {
	aggregates := make(map[groupModelPerfKey]perfAccumulator)
	if LOG_DB != nil {
		var rows []perfMetricAggregateRow
		groupExpr := fmt.Sprintf("COALESCE(NULLIF(%s, ''), 'default')", perfMetricGroupCol())
		query := LOG_DB.Model(&PerfMetricBucket{}).
			Select(groupExpr + ` AS group_name,
				model_name,
				SUM(request_count) AS request_count,
				SUM(success_count) AS success_count,
				SUM(test_request_count) AS test_request_count,
				SUM(latency_count) AS latency_count,
				SUM(total_latency_ms) AS total_latency_ms,
				SUM(total_ttft_ms) AS total_ttft_ms,
				SUM(ttft_count) AS ttft_count,
				SUM(completion_tokens) AS completion_tokens,
				SUM(total_tps_latency_ms) AS total_tps_latency_ms`).
			Where("model_name <> ''").
			Group(groupExpr + ", model_name")
		if startTime > 0 {
			query = query.Where("bucket_start >= ?", startTime)
		}
		if endTime > 0 {
			query = query.Where("bucket_start <= ?", endTime)
		}
		if err := query.Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			key := groupModelPerfKeyFromValues(row.Group, row.ModelName)
			existing := aggregates[key]
			existing.add(accumulatorFromRow(row))
			aggregates[key] = existing
		}
	}

	for key, acc := range snapshotPendingPerfMetrics() {
		if startTime > 0 && key.bucketStart < startTime {
			continue
		}
		if endTime > 0 && key.bucketStart > endTime {
			continue
		}
		if strings.TrimSpace(key.modelName) == "" {
			continue
		}
		perfKey := groupModelPerfKeyFromValues(key.group, key.modelName)
		existing := aggregates[perfKey]
		existing.add(acc)
		aggregates[perfKey] = existing
	}

	keys := make([]groupModelPerfKey, 0, len(aggregates))
	for key := range aggregates {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].group == keys[j].group {
			return keys[i].model < keys[j].model
		}
		return keys[i].group < keys[j].group
	})

	stats := make([]GroupModelPerfStat, 0, len(keys))
	for _, key := range keys {
		acc := aggregates[key]
		avgLatencyMs, avgTTFTMs, _, avgTps := acc.summary()
		stats = append(stats, GroupModelPerfStat{
			Group:             key.group,
			ModelName:         key.model,
			RequestCount:      acc.requestCount,
			LatencyCount:      acc.latencyCount,
			TotalLatencyMs:    acc.totalLatencyMs,
			TotalTTFTMs:       acc.totalTTFTMs,
			TTFTCount:         acc.ttftCount,
			CompletionTokens:  acc.completionTokens,
			TotalTPSLatencyMs: acc.totalTPSLatencyMs,
			AvgTTFTMs:         avgTTFTMs,
			AvgLatencyMs:      avgLatencyMs,
			AvgTps:            avgTps,
		})
	}
	return stats, nil
}

func GetPerformanceMetrics(modelName string, hours int) (PerformanceMetrics, error) {
	modelName = strings.TrimSpace(modelName)
	startTimestamp := time.Now().Add(-time.Duration(hours) * time.Hour).Unix()

	var rows []perfMetricAggregateRow
	groupCol := perfMetricGroupCol()
	err := LOG_DB.Model(&PerfMetricBucket{}).
		Select(`bucket_start,
			bucket_seconds,
			`+groupCol+` AS group_name,
			SUM(request_count) AS request_count,
			SUM(success_count) AS success_count,
			SUM(test_request_count) AS test_request_count,
			SUM(latency_count) AS latency_count,
			SUM(total_latency_ms) AS total_latency_ms,
			SUM(total_ttft_ms) AS total_ttft_ms,
			SUM(ttft_count) AS ttft_count,
			SUM(completion_tokens) AS completion_tokens,
			SUM(total_tps_latency_ms) AS total_tps_latency_ms`).
		Where("bucket_start >= ?", startTimestamp).
		Where("model_name = ?", modelName).
		Group("bucket_start, bucket_seconds, " + groupCol).
		Order("bucket_start ASC").
		Scan(&rows).Error
	if err != nil {
		return PerformanceMetrics{}, err
	}
	rows = append(rows, pendingPerfMetricRows(startTimestamp, modelName)...)

	type groupedAccumulator struct {
		total  perfAccumulator
		series map[int64]*perfAccumulator
	}

	groups := make(map[string]*groupedAccumulator)
	for _, row := range rows {
		groupName := strings.TrimSpace(row.Group)
		if groupName == "" {
			groupName = "default"
		}
		group, ok := groups[groupName]
		if !ok {
			group = &groupedAccumulator{series: make(map[int64]*perfAccumulator)}
			groups[groupName] = group
		}
		acc := accumulatorFromRow(row)
		group.total.add(acc)
		bucket := group.series[row.BucketStart]
		if bucket == nil {
			bucket = &perfAccumulator{}
			group.series[row.BucketStart] = bucket
		}
		bucket.add(acc)
	}

	groupNames := make([]string, 0, len(groups))
	for groupName := range groups {
		groupNames = append(groupNames, groupName)
	}
	sort.Strings(groupNames)

	var total perfAccumulator
	resultGroups := make([]PerformanceGroup, 0, len(groupNames))
	for _, groupName := range groupNames {
		group := groups[groupName]
		total.add(group.total)
		avgLatencyMs, avgTTFTMs, successRate, avgTps := group.total.summary()

		bucketTsList := make([]int64, 0, len(group.series))
		for bucketTs := range group.series {
			bucketTsList = append(bucketTsList, bucketTs)
		}
		sort.Slice(bucketTsList, func(i, j int) bool {
			return bucketTsList[i] < bucketTsList[j]
		})

		series := make([]PerformanceSeriesPoint, 0, len(bucketTsList))
		for _, bucketTs := range bucketTsList {
			bucketLatencyMs, bucketTTFTMs, bucketSuccessRate, bucketTps := group.series[bucketTs].summary()
			series = append(series, PerformanceSeriesPoint{
				Ts:           bucketTs,
				AvgTTFTMs:    bucketTTFTMs,
				AvgLatencyMs: bucketLatencyMs,
				SuccessRate:  bucketSuccessRate,
				AvgTps:       bucketTps,
			})
		}

		resultGroups = append(resultGroups, PerformanceGroup{
			Group:        groupName,
			AvgTTFTMs:    avgTTFTMs,
			AvgLatencyMs: avgLatencyMs,
			SuccessRate:  successRate,
			AvgTps:       avgTps,
			Series:       series,
		})
	}

	metrics := PerformanceMetrics{
		ModelName:    modelName,
		SeriesSchema: common.GetPerfMetricsConfig().BucketTime,
		Groups:       resultGroups,
	}
	if total.requestCount > 0 {
		summary := total.modelSummary(modelName)
		metrics.Summary = &summary
	}
	return metrics, nil
}

func accumulatorFromRow(row perfMetricAggregateRow) perfAccumulator {
	return perfAccumulator{
		requestCount:      row.RequestCount,
		successCount:      row.SuccessCount,
		testRequestCount:  row.TestRequestCount,
		latencyCount:      perfMetricLatencyCountFromRow(row),
		totalLatencyMs:    row.TotalLatencyMs,
		totalTTFTMs:       row.TotalTTFTMs,
		ttftCount:         row.TTFTCount,
		completionTokens:  row.CompletionTokens,
		totalTPSLatencyMs: row.TotalTPSLatencyMs,
	}
}

func perfMetricLatencyCountFromRow(row perfMetricAggregateRow) int64 {
	if row.LatencyCount > 0 || row.TotalLatencyMs <= 0 {
		return row.LatencyCount
	}
	return row.SuccessCount
}

func (a *perfAccumulator) add(other perfAccumulator) {
	a.requestCount += other.requestCount
	a.successCount += other.successCount
	a.testRequestCount += other.testRequestCount
	a.latencyCount += other.latencyCount
	a.totalLatencyMs += other.totalLatencyMs
	a.totalTTFTMs += other.totalTTFTMs
	a.ttftCount += other.ttftCount
	a.completionTokens += other.completionTokens
	a.totalTPSLatencyMs += other.totalTPSLatencyMs
}

func (a perfAccumulator) modelSummary(modelName string) PerfModelSummary {
	latency, ttft, successRate, tps := a.summary()
	return PerfModelSummary{
		ModelName:    modelName,
		AvgTTFTMs:    ttft,
		AvgLatencyMs: latency,
		SuccessRate:  successRate,
		AvgTps:       tps,
		RequestCount: a.requestCount,
	}
}

func (a perfAccumulator) summary() (avgLatencyMs float64, avgTTFTMs float64, successRate float64, avgTps float64) {
	if a.requestCount > 0 {
		successRate = roundFloat(float64(a.successCount)/float64(a.requestCount)*100, 2)
	}
	if a.latencyCount > 0 {
		avgLatencyMs = roundFloat(float64(a.totalLatencyMs)/float64(a.latencyCount), 2)
	}
	if a.ttftCount > 0 {
		avgTTFTMs = roundFloat(float64(a.totalTTFTMs)/float64(a.ttftCount), 2)
	}
	if a.totalTPSLatencyMs > 0 {
		avgTps = roundFloat(float64(a.completionTokens)/(float64(a.totalTPSLatencyMs)/1000), 2)
	}
	return avgLatencyMs, avgTTFTMs, successRate, avgTps
}

func roundFloat(value float64, precision int) float64 {
	if precision < 0 {
		return value
	}
	multiplier := math.Pow10(precision)
	return math.Round(value*multiplier) / multiplier
}

func perfGroupHealthStatus(requestCount int64, successRate float64) string {
	if requestCount <= 0 {
		return "empty"
	}
	if successRate >= 99 {
		return "ok"
	}
	if successRate >= 95 {
		return "warning"
	}
	return "error"
}

func perfMetricGroupCol() string {
	if logGroupCol != "" {
		return logGroupCol
	}
	if common.UsingPostgreSQL {
		return `"group"`
	}
	return "`group`"
}
