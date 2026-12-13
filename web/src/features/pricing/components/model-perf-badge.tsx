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
import { memo } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import {
  formatLatency,
  formatThroughput,
} from '@/features/performance-metrics/lib/format'
import { isSuccessRate, type ModelPerfStats } from '../lib/model-performance'

export type ModelPerfBadgeData = ModelPerfStats

export interface ModelPerfBadgeProps extends React.HTMLAttributes<HTMLDivElement> {
  perf: ModelPerfBadgeData | undefined
}

function BadgeMetric(props: { label: string; title: string; value: string }) {
  return (
    <span
      title={`${props.title}: ${props.value}`}
      className='inline-flex flex-col gap-0.5 whitespace-nowrap'
    >
      <span className='text-muted-foreground'>{props.label}</span>
      <span className='text-foreground font-mono font-medium'>
        {props.value}
      </span>
    </span>
  )
}

function SuccessBars(props: { rate: number }) {
  const { t } = useTranslation()
  if (!isSuccessRate(props.rate)) {
    return <span title={t('Success rate')}>—</span>
  }
  const label = `${t('Success rate')}: ${props.rate.toFixed(2)}%`
  const isHealthy = props.rate >= 99.9
  const hasTwoBars = props.rate >= 99
  const activeBarColor = cn(
    'bg-rose-500 dark:bg-rose-400',
    hasTwoBars && 'bg-amber-500 dark:bg-amber-400',
    isHealthy && 'bg-emerald-500 dark:bg-emerald-400'
  )
  const inactiveBarColor = 'bg-foreground/15 dark:bg-foreground/20'

  return (
    <span
      role='img'
      title={label}
      aria-label={label}
      className='inline-flex h-3.5 items-end gap-0.5'
    >
      <span className={cn('h-1.5 w-[3px] rounded-full', activeBarColor)} />
      <span
        className={cn(
          'h-2.5 w-[3px] rounded-full',
          hasTwoBars ? activeBarColor : inactiveBarColor
        )}
      />
      <span
        className={cn(
          'h-3.5 w-[3px] rounded-full',
          isHealthy ? activeBarColor : inactiveBarColor
        )}
      />
    </span>
  )
}

export const ModelPerfBadge = memo(function ModelPerfBadge(
  props: ModelPerfBadgeProps
) {
  const { t } = useTranslation()
  const perf = props.perf
  if (!perf) return null

  return (
    <div
      className={cn(
        'inline-flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-[11px] tabular-nums',
        props.className
      )}
    >
      <BadgeMetric
        label={t('Throughput short')}
        title={t('Throughput')}
        value={formatThroughput(perf.avg_tps).replace(' t/s', 'tps')}
      />
      <BadgeMetric
        label={t('TTFT')}
        title={`TTFT · ${t('Average first-token latency')}`}
        value={formatLatency(perf.avg_ttft_ms ?? Number.NaN)}
      />
      <BadgeMetric
        label={t('Latency short')}
        title={t('Average latency')}
        value={formatLatency(perf.avg_latency_ms)}
      />
      <SuccessBars rate={perf.success_rate} />
    </div>
  )
})
