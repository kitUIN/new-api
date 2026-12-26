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
import { useMemo } from 'react'
import { Gauge, HeartPulse, Timer } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Skeleton } from '@/components/ui/skeleton'
import { MetricCell } from '@/components/metric-cell'
import {
  formatLatency,
  formatThroughput,
  formatUptimePct,
} from '@/features/performance-metrics/lib/format'
import type { PerfModelSummary } from '@/features/performance-metrics/types'

type Metric = 'avg_latency_ms' | 'avg_tps' | 'success_rate'

function simpleAverage(
  rows: PerfModelSummary[],
  metric: Metric,
  isValid: (value: number) => boolean
): number {
  let total = 0
  let count = 0
  for (const row of rows) {
    const value = Number(row[metric])
    if (!isValid(value)) continue
    total += value
    count++
  }
  return count > 0 ? total / count : NaN
}

function rateTextClass(rate: number): string {
  if (!Number.isFinite(rate)) return 'text-muted-foreground'
  if (rate >= 99.9) return 'text-success'
  if (rate >= 99) return 'text-warning'
  return 'text-destructive'
}

function rateDotClass(rate: number): string {
  if (!Number.isFinite(rate)) return 'bg-muted-foreground'
  if (rate >= 99.9) return 'bg-success'
  if (rate >= 99) return 'bg-warning'
  return 'bg-destructive'
}

function summarize(models: PerfModelSummary[]) {
  return {
    avgLatencyMs: Math.round(
      simpleAverage(
        models,
        'avg_latency_ms',
        (v) => Number.isFinite(v) && v > 0
      )
    ),
    avgTps: simpleAverage(
      models,
      'avg_tps',
      (v) => Number.isFinite(v) && v > 0
    ),
    successRate: simpleAverage(models, 'success_rate', Number.isFinite),
  }
}

type PerformanceProps = {
  models: PerfModelSummary[]
  loading: boolean
  inline?: boolean
}

export function PerformanceSummary(props: PerformanceProps) {
  const { t } = useTranslation()
  const summary = useMemo(() => summarize(props.models), [props.models])
  const variant = props.inline ? 'inline' : 'default'
  return (
    <div
      className={
        props.inline
          ? 'flex flex-wrap items-center gap-x-5 gap-y-2'
          : 'grid grid-cols-3 gap-2'
      }
    >
      <MetricCell
        variant={variant}
        icon={HeartPulse}
        label={t('Success rate')}
        value={formatUptimePct(summary.successRate)}
        loading={props.loading}
        valueClassName={rateTextClass(summary.successRate)}
      />
      <MetricCell
        variant={variant}
        icon={Timer}
        label={t('Average latency')}
        value={formatLatency(summary.avgLatencyMs)}
        loading={props.loading}
      />
      <MetricCell
        variant={variant}
        icon={Gauge}
        label={t('Throughput')}
        value={formatThroughput(summary.avgTps)}
        loading={props.loading}
      />
    </div>
  )
}

export function TopModelRates(props: PerformanceProps) {
  const { t } = useTranslation()
  if (props.loading) {
    if (props.inline) return null
    return (
      <div className='space-y-1'>
        {Array.from({ length: 3 }).map((_, i) => (
          <Skeleton key={i} className='h-5 w-full rounded' />
        ))}
      </div>
    )
  }
  if (!props.models.length) return null
  return (
    <div>
      {!props.inline && (
        <span className='text-muted-foreground mb-1 block text-[11px] font-medium'>
          {t('Top models by traffic')}
        </span>
      )}
      <div
        className={
          props.inline
            ? 'flex flex-wrap items-center gap-1.5'
            : 'grid grid-cols-1 gap-x-4 sm:grid-cols-2'
        }
      >
        {props.models.slice(0, 5).map((model) => (
          <span
            key={model.model_name}
            className={cn(
              'inline-flex min-w-0 items-center gap-1.5 py-1 font-mono text-[11px]',
              props.inline
                ? 'bg-muted/50 rounded-full px-2.5'
                : 'justify-between rounded px-1.5'
            )}
          >
            <span
              className={cn('truncate', props.inline && 'max-w-40')}
              title={model.model_name}
            >
              {model.model_name}
            </span>
            <span className='flex shrink-0 items-center gap-1'>
              <span
                className={cn(
                  'size-1.5 rounded-full',
                  rateDotClass(model.success_rate)
                )}
                aria-hidden='true'
              />
              <span
                className={cn(
                  'font-semibold tabular-nums',
                  rateTextClass(model.success_rate)
                )}
              >
                {formatUptimePct(model.success_rate)}
              </span>
            </span>
          </span>
        ))}
      </div>
    </div>
  )
}
