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
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatUptimePct } from '@/features/performance-metrics/lib/format'
import type { PerformanceGroup } from '@/features/performance-metrics/types'
import {
  formatBucketTooltip,
  isSuccessRate,
  type PerformanceBucket,
} from '../lib/model-performance'

// Draw the whole time window in a fixed width, with one SVG path per status
// rather than a separate tooltip and DOM subtree for each of 1,440 minutes.
function buildBars(buckets: PerformanceBucket[], group: string) {
  const paths = { healthy: '', degraded: '', failed: '' }
  const width = buckets.length > 48 ? 1 : 0.78
  let last = -1
  buckets.forEach((bucket, index) => {
    const rate = bucket.groupRates.get(group)
    if (rate === undefined) return
    last = index
    const bar = `M${index} 100h${width}v-`
    if (rate >= 99) paths.healthy += `${bar}100h-${width}Z`
    else if (rate >= 95) paths.degraded += `${bar}72h-${width}Z`
    else paths.failed += `${bar}40h-${width}Z`
  })
  return { paths, last }
}

function GroupTimeline(props: { group: string; buckets: PerformanceBucket[] }) {
  const { t } = useTranslation()
  const [cursor, setCursor] = useState<number | null>(null)
  const { paths, last } = useMemo(
    () => buildBars(props.buckets, props.group),
    [props.buckets, props.group]
  )
  if (last < 0) return null

  const count = props.buckets.length
  const index = Math.min(cursor ?? last, count - 1)
  const point = props.buckets[index]
  const rate = point.groupRates.get(props.group)
  const time = formatBucketTooltip(point.ts)
  const value = rate === undefined ? t('No data') : formatUptimePct(rate)

  return (
    <Tooltip>
      <TooltipTrigger
        render={<span />}
        role='slider'
        tabIndex={0}
        aria-label={`${props.group} · ${t('Success rate')}`}
        aria-valuemin={0}
        aria-valuemax={count - 1}
        aria-valuenow={index}
        aria-valuetext={`${time} · ${value}`}
        className='focus-visible:ring-ring group/timeline relative h-4 w-24 shrink-0 cursor-crosshair rounded-sm focus-visible:ring-2 focus-visible:outline-none'
        onPointerMove={(event) => {
          const bounds = event.currentTarget.getBoundingClientRect()
          if (!bounds.width) return
          const position = (event.clientX - bounds.left) / bounds.width
          const next = Math.floor(position * count)
          setCursor(Math.max(0, Math.min(count - 1, next)))
        }}
        onKeyDown={(event) => {
          switch (event.key) {
            case 'ArrowLeft':
            case 'ArrowDown':
              setCursor(Math.max(0, index - 1))
              break
            case 'ArrowRight':
            case 'ArrowUp':
              setCursor(Math.min(count - 1, index + 1))
              break
            case 'Home':
              setCursor(0)
              break
            case 'End':
              setCursor(count - 1)
              break
            default:
              return
          }
          event.preventDefault()
        }}
      >
        <svg
          viewBox={`0 0 ${count} 100`}
          preserveAspectRatio='none'
          className='size-full'
          aria-hidden='true'
        >
          <path d={paths.healthy} className='fill-emerald-500' />
          <path d={paths.degraded} className='fill-amber-500' />
          <path d={paths.failed} className='fill-rose-500' />
        </svg>
        <span
          aria-hidden='true'
          className='bg-foreground absolute inset-y-0 hidden w-px group-hover/timeline:block group-focus-visible/timeline:block'
          style={{ left: `${((index + 0.5) / count) * 100}%` }}
        />
      </TooltipTrigger>
      <TooltipContent side='top' className='font-mono text-xs'>
        {time} · {value}
      </TooltipContent>
    </Tooltip>
  )
}

export function UptimeSparkline(props: {
  group: PerformanceGroup
  buckets: PerformanceBucket[]
}) {
  const rate = props.group.success_rate
  const valid = isSuccessRate(rate)
  return (
    <div className='flex items-center gap-2'>
      <GroupTimeline group={props.group.group} buckets={props.buckets} />
      <span
        className={cn(
          'font-mono text-sm font-semibold tabular-nums',
          valid && rate >= 99 && 'text-emerald-600 dark:text-emerald-400',
          valid &&
            rate >= 95 &&
            rate < 99 &&
            'text-amber-600 dark:text-amber-400',
          valid && rate < 95 && 'text-rose-600 dark:text-rose-400'
        )}
      >
        {valid ? formatUptimePct(rate) : '—'}
      </span>
    </div>
  )
}
