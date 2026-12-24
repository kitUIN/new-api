package model

import (
	"fmt"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestRecentWindowAggregatesBySecond(t *testing.T) {
	ResetPerfMetricsForTest()
	t.Cleanup(ResetPerfMetricsForTest)
	now := time.Now().Unix()
	key := perfRecentKey{Group: "g", Success: true}
	for range 500 {
		recentPerfMetrics.add(now, key)
	}
	recentPerfMetrics.add(now-620, key)
	recentPerfMetrics.add(now, perfRecentKey{Group: "g", IsTestRequest: true})
	recentPerfMetrics.add(now, perfRecentKey{Group: "g"})
	recentPerfMetrics.add(now-1801, key)
	samples := snapshotRecentPerfMetrics()
	require.Len(t, samples, 4)
	stats := buildRecentGroupWindowStats(samples, now-600, now-1200)["g"]
	require.EqualValues(t, 501, stats.TenMinutes.requestCount)
	require.EqualValues(t, 501, stats.TwentyMinutes.successCount)
	acc := currentGroupHealthBucketFallbacks(samples, now, now+1)["g"]
	require.EqualValues(t, 502, acc.requestCount)
	require.EqualValues(t, 1, acc.testRequestCount)
}

func BenchmarkRecordPerfWindow(b *testing.B) {
	if !common.GetPerfMetricsConfig().Enabled {
		b.Fatal("metrics disabled")
	}
	for _, n := range []int{1800, 18000, 180000, 900000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			ResetPerfMetricsForTest()
			now := time.Now().Unix()
			for i := range n {
				recentPerfMetrics.add(now-int64(1799-i*1800/n), perfRecentKey{Group: "group", Success: true})
			}
			input := PerfMetricSample{Timestamp: now, Group: "group", ModelName: "model", Success: true}
			b.ReportAllocs()
			for b.Loop() {
				RecordPerfMetricSample(input)
			}
		})
	}
}
