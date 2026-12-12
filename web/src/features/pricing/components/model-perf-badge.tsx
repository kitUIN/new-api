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

export type ModelPerfBadgeData = {
  avg_latency_ms: number
  success_rate: number
  avg_tps: number
}

export interface ModelPerfBadgeProps extends React.HTMLAttributes<HTMLDivElement> {
  perf: ModelPerfBadgeData | undefined
}

function formatCompactThroughput(tps: number): string {
  return formatThroughput(tps).replace(' t/s', 'tps')
}

export const ModelPerfBadge = memo(function ModelPerfBadge(
  props: ModelPerfBadgeProps
) {
  const { t } = useTranslation()

  if (!props.perf) {
    return null
  }

  const { avg_latency_ms, avg_tps, success_rate } = props.perf

  const isHealthy = success_rate >= 99.9
  const isDegraded = success_rate >= 99 && success_rate < 99.9
  const activeBarColor = isHealthy
    ? 'bg-emerald-500 dark:bg-emerald-400'
    : isDegraded
      ? 'bg-amber-500 dark:bg-amber-400'
      : 'bg-rose-500 dark:bg-rose-400'
  const inactiveBarColor = 'bg-foreground/15 dark:bg-foreground/20'
  const latencyText = avg_latency_ms > 0 ? formatLatency(avg_latency_ms) : '—'
  const throughputText = formatCompactThroughput(avg_tps)

  return (
    <div
      className={cn(
        'inline-flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[11px] tabular-nums',
        props.className
      )}
    >
      <span
        title={`${t('Average latency')}: ${latencyText}`}
        className='inline-flex items-center gap-1 whitespace-nowrap'
      >
        <span className='text-muted-foreground hidden sm:inline'>
          {t('Latency short')}
        </span>
        <span className='text-foreground font-mono font-medium'>
          {latencyText}
        </span>
      </span>
      <span aria-hidden='true' className='bg-border h-3 w-px shrink-0' />
      <span
        title={`${t('Throughput')}: ${formatThroughput(avg_tps)}`}
        className='inline-flex items-center gap-1 whitespace-nowrap'
      >
        <span className='text-muted-foreground hidden sm:inline'>
          {t('Throughput short')}
        </span>
        <span className='text-foreground font-mono font-medium'>
          {throughputText}
        </span>
      </span>
      <span aria-hidden='true' className='bg-border h-3 w-px shrink-0' />
      <span
        title={`${t('Success rate')}: ${success_rate.toFixed(1)}%`}
        aria-label={`${t('Success rate')}: ${success_rate.toFixed(1)}%`}
        className='inline-flex h-3.5 items-end gap-0.5'
      >
        <span className={cn('h-1.5 w-[3px] rounded-full', activeBarColor)} />
        <span
          className={cn(
            'h-2.5 w-[3px] rounded-full',
            isHealthy || isDegraded ? activeBarColor : inactiveBarColor
          )}
        />
        <span
          className={cn(
            'h-3.5 w-[3px] rounded-full',
            isHealthy ? activeBarColor : inactiveBarColor
          )}
        />
      </span>
    </div>
  )
})
