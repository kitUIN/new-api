/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'
import type {
  PerformanceGroup,
  PerformanceSeriesPoint,
} from '@/features/performance-metrics/types'
import {
  bucketMinutes,
  buildPerformanceBuckets,
  formatBucketTime,
  formatBucketTooltip,
  summarizePerformance,
} from './model-performance'

function point(ts: number, ttft: number, rate: number): PerformanceSeriesPoint {
  return {
    ts,
    avg_ttft_ms: ttft,
    avg_latency_ms: 900,
    avg_tps: 50,
    success_rate: rate,
  }
}

function group(
  name: string,
  series: PerformanceSeriesPoint[]
): PerformanceGroup {
  return {
    group: name,
    avg_ttft_ms: 200,
    avg_latency_ms: 1100,
    avg_tps: 50,
    success_rate: 99,
    series,
  }
}

describe('model performance summary', () => {
  const groups = [
    group('a', []),
    {
      ...group('b', []),
      avg_ttft_ms: 0,
      avg_tps: 100,
      avg_latency_ms: 300,
      success_rate: 0,
    },
  ]

  test('uses the weighted summary without substituting group values', () => {
    const summary = {
      avg_tps: 60,
      avg_ttft_ms: 140,
      avg_latency_ms: 470,
      success_rate: 95,
    }
    assert.deepEqual(summarizePerformance({ groups, summary }), summary)
    const partial = { ...summary, avg_ttft_ms: undefined }
    assert.equal(
      summarizePerformance({ groups, summary: partial }).avg_ttft_ms,
      undefined
    )
  })

  test('only falls back for legacy payloads and accepts real 0% rates', () => {
    assert.deepEqual(summarizePerformance({ groups }), {
      avg_tps: 75,
      avg_ttft_ms: 200,
      avg_latency_ms: 700,
      success_rate: 49.5,
    })
    const empty = summarizePerformance({ groups: [] })
    assert.ok(!Number.isFinite(empty.avg_ttft_ms))
    assert.ok(!Number.isFinite(empty.success_rate))
  })
})

describe('performance time buckets', () => {
  const ts = new Date(2026, 5, 12, 12, 7).getTime() / 1000

  test('merges only matching minutes and leaves gaps empty', () => {
    const buckets = buildPerformanceBuckets(
      [
        group('a', [point(ts + 180, 0, 0), point(ts, 110, 98)]),
        group('b', [point(ts, 90, 100), point(ts + 60, 220, Number.NaN)]),
      ],
      bucketMinutes('minute')
    )
    assert.deepEqual(
      buckets.map((b) => [b.ts, b.ttft, b.successRate]),
      [
        [ts, 100, 99],
        [ts + 60, 220, null],
        [ts + 120, null, null],
        [ts + 180, null, 0],
      ]
    )
    assert.equal(buckets[0].groupRates.get('a'), 98)
    assert.equal(buckets[0].groupRates.get('b'), 100)
    assert.equal(buckets[2].groupRates.size, 0)
    assert.equal(buckets[3].groupRates.get('a'), 0)
  })

  test('respects the series schema without rounding away actual points', () => {
    const groups = [group('a', [point(ts, 100, 99), point(ts + 3600, 95, 98)])]
    const size = (schema: string) =>
      buildPerformanceBuckets(groups, bucketMinutes(schema)).length
    assert.equal(size('5min'), 13)
    assert.equal(size('10min'), 7)
    assert.equal(size('hour'), 2)
    assert.equal(bucketMinutes('unknown'), undefined)
    assert.equal(buildPerformanceBuckets(groups).length, 2)
    const mixed = [group('b', [point(ts, 45, 97), point(ts + 60, 0, 99)])]
    const buckets = buildPerformanceBuckets(mixed, bucketMinutes('hour'))
    assert.deepEqual(
      buckets.map((bucket) => bucket.ts),
      [ts, ts + 60]
    )
  })

  test('retains all 1,440 minutes and formats local times', () => {
    const series = Array.from({ length: 1440 }, (_, i) =>
      point(ts + i * 60, i + 1, 100)
    )
    const buckets = buildPerformanceBuckets([group('a', series)], 1)
    assert.equal(buckets.length, 1440)
    assert.equal(buckets.at(-1)?.ttft, 1440)
    assert.equal(formatBucketTime(ts), '12:07')
    assert.equal(formatBucketTime(ts + 60), '12:08')
    assert.match(formatBucketTooltip(ts), /^2026-06-12 12:07 [+-]\d\d:\d\d$/)
    assert.notEqual(formatBucketTooltip(ts), formatBucketTooltip(ts + 86400))
  })
})
