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
import dayjs from 'dayjs'
import type {
  PerformanceGroup,
  PerformanceMetricsData,
  PerfModelSummary,
} from '@/features/performance-metrics/types'

// Legacy summary responses omit TTFT. A missing measurement is not a latency.
export type ModelPerfStats = Pick<
  PerfModelSummary,
  'avg_tps' | 'avg_latency_ms' | 'success_rate'
> & { avg_ttft_ms?: number }

export type ModelPerformanceData = Pick<
  PerformanceMetricsData['data'],
  'groups' | 'series_schema'
> & { summary?: ModelPerfStats }

export function isSuccessRate(value: number): boolean {
  return Number.isFinite(value) && value >= 0 && value <= 100
}

function isMeasurement(value: number): boolean {
  return Number.isFinite(value) && value > 0
}

function mean(values: number[]): number {
  if (!values.length) return Number.NaN
  return values.reduce((sum, value) => sum + value, 0) / values.length
}

export function summarizePerformance(
  data?: ModelPerformanceData
): ModelPerfStats {
  // Prefer the server's sample-weighted summary as a whole. Only legacy
  // responses need the unweighted fallback, since groups lack sample counts.
  if (data?.summary) return data.summary
  const groups = data?.groups ?? []
  return {
    avg_tps: mean(groups.map((g) => g.avg_tps).filter(isMeasurement)),
    avg_ttft_ms: mean(groups.map((g) => g.avg_ttft_ms).filter(isMeasurement)),
    avg_latency_ms: mean(
      groups.map((g) => g.avg_latency_ms).filter(isMeasurement)
    ),
    success_rate: mean(groups.map((g) => g.success_rate).filter(isSuccessRate)),
  }
}

export function bucketMinutes(schema?: string): number | undefined {
  switch (schema) {
    case 'minute':
      return 1
    case '5min':
      return 5
    case '10min':
      return 10
    case 'hour':
      return 60
  }
}

export type PerformanceBucket = {
  ts: number
  ttft: number | null
  successRate: number | null
  groupRates: Map<string, number>
}

export function buildPerformanceBuckets(
  groups: PerformanceGroup[],
  minutes?: number
): PerformanceBucket[] {
  const samples = new Map<
    number,
    { ttfts: number[]; groupRates: Map<string, number> }
  >()
  for (const group of groups) {
    for (const point of group.series ?? []) {
      const ts = point.ts
      if (!Number.isSafeInteger(ts) || ts <= 0) continue
      let sample = samples.get(ts)
      if (!sample) {
        sample = { ttfts: [], groupRates: new Map() }
        samples.set(ts, sample)
      }
      if (isMeasurement(point.avg_ttft_ms)) {
        sample.ttfts.push(point.avg_ttft_ms)
      }
      if (isSuccessRate(point.success_rate)) {
        sample.groupRates.set(group.group, point.success_rate)
      }
    }
  }

  // Use the original Unix seconds as the identity, even when the configured
  // cadence changed mid-window. Empty slots are gaps, never failures or zeros.
  const buckets: PerformanceBucket[] = []
  const step = minutes ? minutes * 60 : 0
  const sorted = Array.from(samples.entries()).sort(([a], [b]) => a - b)
  for (const [ts, sample] of sorted) {
    const prev = buckets.at(-1)?.ts
    if (prev && step >= 60 && ts - prev <= 24 * 3600) {
      for (let gap = prev + step; gap < ts; gap += step) {
        buckets.push({
          ts: gap,
          ttft: null,
          successRate: null,
          groupRates: new Map(),
        })
      }
    }
    const rates = Array.from(sample.groupRates.values())
    buckets.push({
      ts,
      ttft: sample.ttfts.length ? mean(sample.ttfts) : null,
      successRate: rates.length ? mean(rates) : null,
      groupRates: sample.groupRates,
    })
  }
  return buckets
}

export function formatBucketTime(ts: number): string {
  return dayjs.unix(ts).format('HH:mm')
}

export function formatBucketTooltip(ts: number): string {
  return dayjs.unix(ts).format('YYYY-MM-DD HH:mm Z')
}
