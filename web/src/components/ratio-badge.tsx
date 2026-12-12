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
/* eslint-disable react-refresh/only-export-components */
import { Clock, Crown } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { TimedRatioSnapshot } from '@/lib/api'
import { cn } from '@/lib/utils'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'

const BASE_BADGE_CLASS =
  'inline-flex h-5 w-fit max-w-full shrink-0 items-center justify-center rounded-full border font-mono text-xs leading-none font-medium whitespace-nowrap tabular-nums transition-colors'

const SINGLE_BADGE_LAYOUT = 'gap-1 px-1.5'

const SURFACE_STYLES = {
  default: {
    normal:
      'border-success/20 bg-success/10 text-success dark:border-success/25 dark:bg-success/12',
    timed:
      'border-amber-500/25 bg-amber-500/[0.08] text-amber-700 hover:bg-amber-500/[0.14] dark:border-amber-400/25 dark:bg-amber-400/[0.11] dark:text-amber-300 dark:hover:bg-amber-400/[0.18]',
    subscription:
      'border-violet-500/25 bg-violet-500/[0.08] text-violet-700 hover:bg-violet-500/[0.14] dark:border-violet-400/25 dark:bg-violet-400/[0.11] dark:text-violet-300 dark:hover:bg-violet-400/[0.18]',
    splitOuter:
      'group/ratio overflow-hidden border-border/80 bg-background/60 hover:border-foreground/25 dark:border-border/80 dark:bg-card/40 dark:hover:border-foreground/30',
    splitTimed:
      'inline-flex h-full items-center gap-1 bg-amber-500/[0.09] px-1.5 text-amber-700 transition-colors group-hover/ratio:bg-amber-500/[0.15] dark:bg-amber-400/[0.12] dark:text-amber-300 dark:group-hover/ratio:bg-amber-400/[0.18]',
    splitSubscription:
      'inline-flex h-full items-center justify-center border-l border-border/60 bg-violet-500/[0.09] pr-1.5 pl-1 text-violet-700 transition-colors group-hover/ratio:bg-violet-500/[0.15] dark:border-border/70 dark:bg-violet-400/[0.13] dark:text-violet-300 dark:group-hover/ratio:bg-violet-400/[0.20]',
  },
  inverted: {
    normal:
      'border-emerald-400/30 bg-emerald-400/15 text-emerald-300 dark:border-emerald-600/30 dark:bg-emerald-600/15 dark:text-emerald-700',
    timed:
      'border-amber-400/30 bg-amber-400/15 text-amber-300 dark:border-amber-600/30 dark:bg-amber-600/15 dark:text-amber-700',
    subscription:
      'border-violet-400/30 bg-violet-400/15 text-violet-300 dark:border-violet-600/30 dark:bg-violet-600/15 dark:text-violet-700',
    splitOuter:
      'group/ratio overflow-hidden border-background/25 bg-background/5',
    splitTimed:
      'inline-flex h-full items-center gap-1 bg-amber-400/15 px-1.5 text-amber-300 dark:bg-amber-600/15 dark:text-amber-700',
    splitSubscription:
      'inline-flex h-full items-center justify-center border-l border-background/20 bg-violet-400/15 pr-1.5 pl-1 text-violet-300 dark:bg-violet-600/15 dark:text-violet-700',
  },
} as const

/** Formats a ratio as a compact string without trailing zeros, e.g. `1.5`. */
export function formatRatioValue(ratio: number): string {
  if (!Number.isFinite(ratio)) return '-'
  return ratio % 1 === 0 ? String(ratio) : String(Number(ratio.toFixed(4)))
}

/** Formats a ratio with the `x` suffix; strings are returned unchanged. */
export function formatRatioLabel(ratio: number | string): string {
  return typeof ratio === 'number' ? `${formatRatioValue(ratio)}x` : ratio
}

function formatTimedRatioEnd(end: number): string {
  return new Date(end * 1000).toLocaleString('sv-SE', {
    timeZone: 'Asia/Shanghai',
  })
}

/** Remaining minutes (rounded up) until the timed window ends; 0 when ended. */
export function getTimedRatioRemainingMinutes(
  end: number,
  now: number = Date.now()
): number {
  return Math.max(0, Math.ceil((end * 1000 - now) / 60000))
}

/** Hover-card body for a timed ratio: original, timed, end time and remark. */
export function TimedRatioDetails(props: { snapshot: TimedRatioSnapshot }) {
  const { t } = useTranslation()
  const remaining = getTimedRatioRemainingMinutes(props.snapshot.end)
  const time = `${formatTimedRatioEnd(props.snapshot.end)} (UTC+8)`
  return (
    <div className='space-y-1.5 text-xs'>
      <div className='flex items-center gap-1.5 font-medium text-amber-300 dark:text-amber-700'>
        <Clock
          className='size-3 shrink-0'
          strokeWidth={2.2}
          aria-hidden='true'
        />
        <span>{t('timedRatio.title')}</span>
      </div>
      <dl className='grid grid-cols-[1fr_auto] gap-x-4 gap-y-1 tabular-nums'>
        <dt className='opacity-75'>{t('timedRatio.original')}</dt>
        <dd className='text-right font-mono line-through opacity-75'>
          {formatRatioLabel(props.snapshot.original_ratio)}
        </dd>
        <dt className='opacity-75'>{t('timedRatio.title')}</dt>
        <dd className='text-right font-mono font-semibold text-amber-300 dark:text-amber-700'>
          {formatRatioLabel(props.snapshot.ratio)}
        </dd>
      </dl>
      <p className='text-[11px] opacity-80'>
        {remaining > 0
          ? t('timedRatio.untilRemaining', { time, minutes: remaining })
          : t('timedRatio.untilEnded', { time })}
      </p>
      {props.snapshot.remark && (
        <p className='border-background/15 border-t pt-1.5 text-[11px] break-words whitespace-pre-wrap opacity-85'>
          {t('timedRatio.remark')}: {props.snapshot.remark}
        </p>
      )}
    </div>
  )
}

export type TimedRatioMember = {
  group: string
  timed: TimedRatioSnapshot
}

type RatioBadgeProps = {
  ratio?: number | string | null
  /** A computed total to show instead of the group or timed ratio. */
  displayRatio?: number
  timed?: TimedRatioSnapshot | null
  /** When present, ratio is the original rate and displayRatio is the billed rate. */
  subscriptionRatio?: number
  /** Combination groups: members currently on a timed ratio. */
  timedMembers?: TimedRatioMember[]
  /** Use `'inverted'` when rendered inside an inverted tooltip surface. */
  surface?: 'default' | 'inverted'
  className?: string
  /** Skip the hover card, e.g. when the badge already sits inside a tooltip. */
  disableTooltip?: boolean
}

function TimedMembersDetails(props: { members: TimedRatioMember[] }) {
  return (
    <div className='space-y-2'>
      {props.members.map((member) => (
        <div
          key={member.group}
          className='border-background/15 space-y-1 border-t pt-2 first:border-t-0 first:pt-0'
        >
          <p className='font-mono text-xs font-semibold break-all'>
            {member.group}
          </p>
          <TimedRatioDetails snapshot={member.timed} />
        </div>
      ))}
    </div>
  )
}

/** Timed and subscription markers share a single hover card when both apply. */
export function RatioBadge(props: RatioBadgeProps) {
  const { t } = useTranslation()
  const timed = props.timed
  const timedMembers = props.timedMembers ?? []
  const ratio = props.displayRatio ?? timed?.ratio ?? props.ratio
  if (ratio == null || ratio === '') return null
  const label = formatRatioLabel(ratio)
  const hasTimed = !!timed || timedMembers.length > 0
  const subscription = props.subscriptionRatio
  const hasSubscription = subscription != null && subscription !== 1
  const palette = SURFACE_STYLES[props.surface ?? 'default']

  if (!hasTimed && !hasSubscription) {
    return (
      <span
        className={cn(
          BASE_BADGE_CLASS,
          SINGLE_BADGE_LAYOUT,
          palette.normal,
          props.className
        )}
      >
        <span className='truncate'>{label}</span>
      </span>
    )
  }

  const isSplit = hasTimed && hasSubscription
  const badgeClassName = isSplit
    ? cn(BASE_BADGE_CLASS, palette.splitOuter, props.className, 'px-0')
    : cn(
        BASE_BADGE_CLASS,
        SINGLE_BADGE_LAYOUT,
        hasTimed ? palette.timed : palette.subscription,
        props.className
      )

  const badgeContent = isSplit ? (
    <>
      <span className={palette.splitTimed}>
        <Clock
          className='size-[1em] shrink-0 opacity-85'
          strokeWidth={2.2}
          aria-hidden='true'
        />
        <span className='truncate'>{label}</span>
      </span>
      <span className={palette.splitSubscription} aria-hidden='true'>
        <Crown className='size-[1em] shrink-0 opacity-85' strokeWidth={2.1} />
      </span>
    </>
  ) : (
    <>
      {hasTimed ? (
        <Clock
          className='size-[1em] shrink-0 opacity-85'
          strokeWidth={2.2}
          aria-hidden='true'
        />
      ) : (
        <Crown
          className='size-[1em] shrink-0 opacity-85'
          strokeWidth={2.1}
          aria-hidden='true'
        />
      )}
      <span className='truncate'>{label}</span>
    </>
  )

  const subscriptionLabel = hasSubscription
    ? `${t('subscriptionModelRatio.title')}: ${formatRatioLabel(subscription)}`
    : ''
  const ariaLabel = [
    label,
    hasTimed && t('timedRatio.title'),
    subscriptionLabel,
  ]
    .filter(Boolean)
    .join(', ')

  if (props.disableTooltip) {
    return (
      <span className={badgeClassName} aria-label={ariaLabel}>
        {badgeContent}
      </span>
    )
  }

  return (
    <TooltipProvider delay={200}>
      <Tooltip>
        <TooltipTrigger
          render={
            <span
              className={cn(
                badgeClassName,
                'focus-visible:ring-ring/50 cursor-help outline-none focus-visible:ring-2'
              )}
              aria-label={ariaLabel}
              tabIndex={0}
            />
          }
        >
          {badgeContent}
        </TooltipTrigger>
        <TooltipContent className='block max-w-sm'>
          {timed && <TimedRatioDetails snapshot={timed} />}
          {!timed && timedMembers.length > 0 && (
            <TimedMembersDetails members={timedMembers} />
          )}
          {hasSubscription && (
            <div
              className={cn(
                'space-y-1.5 text-xs',
                hasTimed && 'border-background/15 mt-2 border-t pt-2'
              )}
            >
              <div className='flex items-center justify-between gap-4'>
                <span className='flex items-center gap-1.5 font-medium text-violet-300 dark:text-violet-700'>
                  <Crown
                    className='size-3 shrink-0'
                    strokeWidth={2.1}
                    aria-hidden='true'
                  />
                  {t('subscriptionModelRatio.title')}
                </span>
                <span className='font-mono font-semibold text-violet-300 tabular-nums dark:text-violet-700'>
                  {formatRatioLabel(subscription)}
                </span>
              </div>
              {typeof props.ratio === 'number' && (
                <p className='font-mono text-[11px] tabular-nums opacity-85'>
                  {formatRatioValue(props.ratio)} ×{' '}
                  {formatRatioValue(subscription)} ={' '}
                  <span className='font-semibold opacity-100'>{label}</span>
                </p>
              )}
            </div>
          )}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  )
}
