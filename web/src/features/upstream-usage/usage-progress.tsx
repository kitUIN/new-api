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
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatResetCountdown, usageTone, type UsageProjection } from './lib'

export function UsageProgress(props: {
  label: string
  measure: 'used' | 'remaining'
  value: number
  quotaPercent?: number
  now: number
  projection: UsageProjection | null
}) {
  const { t } = useTranslation()
  const projection = props.projection
  const showUsed = props.measure === 'used'
  const measureLabel = showUsed
    ? t('upstreamUsage.usedShort')
    : t('upstreamUsage.remainingLabel')
  const limit = props.quotaPercent ?? 100
  const frozen = limit > 0 && limit < 100 ? 100 - limit : 0
  const frozenHint = frozen
    ? t('upstreamUsage.frozenQuota', { limit, frozen })
    : undefined
  let forecast: string | undefined
  if (projection) {
    const time = formatResetCountdown(projection.at, props.now)
    const remaining = Number(projection.remaining.toFixed(1))
    forecast =
      projection.remaining === 0
        ? t('upstreamUsage.projectedExhaustion', { time })
        : t('upstreamUsage.projectedRemaining', {
            time,
            remaining,
            used: Number((100 - remaining).toFixed(1)),
          })
  }
  const hint = [frozenHint, forecast].filter(Boolean).join('\n')

  const bar = (
    <div
      role='progressbar'
      aria-label={`${props.label} · ${measureLabel}`}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={props.value}
      aria-description={hint || undefined}
      tabIndex={hint ? 0 : undefined}
      className={cn(
        'relative rounded-full',
        showUsed ? 'bg-muted h-1' : 'bg-foreground/8 dark:bg-foreground/12 h-2',
        hint &&
          'focus-visible:outline-ring cursor-help after:absolute after:inset-x-0 after:-inset-y-2 focus-visible:outline-2 focus-visible:outline-offset-4'
      )}
    >
      <div
        className={cn(
          'h-full rounded-full transition-[width] duration-300 motion-reduce:transition-none',
          showUsed ? 'bg-primary' : usageTone(props.value).bar
        )}
        style={{ width: `${props.value}%` }}
      />
      {frozen > 0 && (
        <span
          aria-hidden='true'
          className={cn(
            'absolute inset-y-0 bg-sky-300 dark:bg-sky-300/90',
            showUsed ? 'right-0 rounded-r-full' : 'left-0 rounded-l-full'
          )}
          style={{ width: `${frozen}%` }}
        />
      )}
      {projection && (
        <span
          aria-hidden='true'
          className='bg-foreground ring-background absolute top-1/2 h-3.5 w-0.5 -translate-x-1/2 -translate-y-1/2 rounded-full ring-1'
          style={{
            left: `${showUsed ? 100 - projection.remaining : projection.remaining}%`,
          }}
        />
      )}
    </div>
  )
  if (!hint) return bar

  return (
    <Tooltip>
      <TooltipTrigger render={bar} />
      <TooltipContent
        sideOffset={8}
        className='max-w-64 leading-relaxed whitespace-pre-line'
      >
        {hint}
      </TooltipContent>
    </Tooltip>
  )
}
