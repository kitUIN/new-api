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
import type { TFunction } from 'i18next'
import { Route } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import type {
  ChannelRouteStep,
  GroupRouteStep,
  LogOtherData,
} from '../../types'
import { DetailSection } from './detail-section'

function groupReason(
  t: TFunction,
  step: GroupRouteStep,
  model: string
): string {
  const rank = step.rank
  switch (step.reason) {
    case 'overflow':
      return t('usageLogs.route.overflow')
    case 'token':
      return t('usageLogs.route.token')
    case 'user':
      return t('usageLogs.route.user')
    case 'playground':
      return t('usageLogs.route.playground')
    case 'drawing':
      return t('usageLogs.route.drawing')
    case 'manual':
      return t('usageLogs.route.manual')
    case 'model_combination':
      return t('usageLogs.route.modelCombination', { model })
    case 'combination':
      return t('usageLogs.route.combination', { model })
    case 'legacy':
      return t('usageLogs.route.legacy', { model })
    case 'direct_member':
      return t('usageLogs.route.directMember')
    case 'member':
      return t('usageLogs.route.member', { rank })
    case 'model_mismatch':
      return t('usageLogs.route.modelMismatch')
    case 'own_fallback':
      return t('usageLogs.route.ownFallback')
    case 'resolution':
      return t('usageLogs.route.resolution')
    case 'breaker':
      return t('usageLogs.route.breaker')
    case 'resume':
      return t('usageLogs.route.resume')
    case 'retry':
      return t('usageLogs.route.retry')
    case 'closed':
      return t('usageLogs.route.closed')
    case 'unavailable':
      return t('usageLogs.route.unavailable')
    case 'auto_session':
      return t('usageLogs.route.autoSession')
    case 'auto_order':
      return t('usageLogs.route.autoOrder', { rank })
    case 'auto_ratio':
      return t('usageLogs.route.autoRatio', { rank })
    case 'rule_ratio':
      return t('usageLogs.route.ruleRatio', { rank })
    case 'rule_balanced':
      return t('usageLogs.route.ruleBalanced', { rank })
    case 'consecutive_failures':
      return t('usageLogs.route.failures')
    case 'slow_ttft':
      return t('usageLogs.route.slow')
    case 'key_failover':
      return t('usageLogs.route.keyFailover', { level: (rank ?? 1) - 1 })
    case 'failover_inactive':
      return t('usageLogs.route.inactive')
    case 'omitted':
      return t('usageLogs.route.omitted')
    default:
      return t('Group')
  }
}

function channelReason(t: TFunction, step: ChannelRouteStep): string {
  switch (step.reason) {
    case 'overflow':
      return t('usageLogs.route.overflow')
    case 'affinity':
      return t('usageLogs.route.affinity')
    case 'resume':
      return t('usageLogs.route.sessionChannel')
    case 'specified':
      return t('usageLogs.route.specified')
    case 'legacy':
      return t('usageLogs.route.bound')
    case 'origin_task':
      return t('usageLogs.route.originTask')
    case 'omitted':
      return t('usageLogs.route.omitted')
  }
  const parts: string[] = []
  if (step.matched_model)
    parts.push(t('usageLogs.route.normalized', { model: step.matched_model }))
  if (step.blocked)
    parts.push(t('usageLogs.route.blocked', { n: step.blocked }))
  parts.push(
    step.priority_retry
      ? t('usageLogs.route.retryPriority', {
          retry: step.priority_retry,
          priority: step.priority,
        })
      : t('usageLogs.route.topPriority', { priority: step.priority })
  )
  if (step.reason === 'priority') parts.push(t('usageLogs.route.only'))
  if (step.reason === 'uniform')
    parts.push(t('usageLogs.route.uniform', { n: step.candidates }))
  if (step.reason === 'weighted' || step.reason === 'weighted_db') {
    parts.push(
      t('usageLogs.route.weighted', {
        n: step.candidates,
        weight: step.weight,
        total: step.total_weight,
      })
    )
    if (step.reason === 'weighted_db') parts.push(t('usageLogs.route.dbWeight'))
  }
  return parts.join(' · ')
}

type RouteTone = 'success' | 'info' | 'warning' | 'danger' | 'neutral'
type RouteRow = {
  name?: string
  detail: string
  final?: string
  tone: RouteTone
}

function getGroupStepTone(reason: string): RouteTone {
  switch (reason) {
    case 'breaker':
    case 'unavailable':
    case 'consecutive_failures':
      return 'danger'
    case 'closed':
    case 'resolution':
    case 'model_mismatch':
    case 'slow_ttft':
    case 'retry':
    case 'overflow':
    case 'key_failover':
    case 'own_fallback':
    case 'resume':
      return 'warning'
    case 'omitted':
    case 'failover_inactive':
      return 'neutral'
    default:
      return 'info'
  }
}

function getChannelStepTone(
  step: ChannelRouteStep,
  isLast: boolean
): RouteTone {
  if (step.reason === 'omitted') return 'neutral'
  if (isLast) return 'success'
  return 'warning'
}

const ROUTE_DOT_CLASS: Record<RouteTone, string> = {
  success:
    'border-emerald-500 bg-emerald-500 ring-3 ring-emerald-500/20 dark:border-emerald-400 dark:bg-emerald-400 dark:ring-emerald-400/25',
  info: 'border-sky-500 bg-sky-500/20 dark:border-sky-400 dark:bg-sky-400/25',
  warning:
    'border-amber-500 bg-amber-500/25 dark:border-amber-400 dark:bg-amber-400/25',
  danger:
    'border-rose-500 bg-rose-500/25 dark:border-rose-400 dark:bg-rose-400/25',
  neutral: 'border-muted-foreground/50 bg-card',
}

const ROUTE_CHIP_CLASS: Record<RouteTone, string> = {
  success:
    'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:border-emerald-400/35 dark:bg-emerald-500/15 dark:text-emerald-300',
  info: 'border-sky-500/30 bg-sky-500/10 text-sky-700 dark:border-sky-400/35 dark:bg-sky-500/15 dark:text-sky-300',
  warning:
    'border-amber-500/35 bg-amber-500/10 text-amber-700 dark:border-amber-400/35 dark:bg-amber-500/15 dark:text-amber-300',
  danger:
    'border-rose-500/30 bg-rose-500/10 text-rose-700 dark:border-rose-400/35 dark:bg-rose-500/15 dark:text-rose-300',
  neutral:
    'border-border/70 bg-muted/45 text-muted-foreground dark:bg-muted/30',
}

const ROUTE_DETAIL_CLASS: Record<RouteTone, string> = {
  success: 'text-muted-foreground',
  info: 'text-muted-foreground',
  warning: 'text-amber-700 dark:text-amber-300',
  danger: 'text-rose-600 dark:text-rose-400',
  neutral: 'text-muted-foreground',
}

function Timeline(props: { rows: RouteRow[] }) {
  return (
    <ol className='min-w-0 text-xs'>
      {props.rows.map((row, index) => (
        <li
          key={index}
          className='relative flex min-w-0 gap-2.5 pb-3 last:pb-0'
        >
          <div
            aria-hidden='true'
            className='flex w-3.5 shrink-0 justify-center'
          >
            {index < props.rows.length - 1 && (
              <span className='bg-border/90 absolute top-2.5 h-full w-px' />
            )}
            <span
              className={cn(
                'relative mt-1.5 size-2.5 rounded-full border-2',
                ROUTE_DOT_CLASS[row.tone]
              )}
            />
          </div>
          <div className='flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1 leading-5 [overflow-wrap:anywhere]'>
            {row.name && (
              <span
                className={cn(
                  'rounded-md border px-1.5 py-0.5 font-mono text-[11px] leading-tight font-medium',
                  ROUTE_CHIP_CLASS[row.tone]
                )}
              >
                {row.name}
              </span>
            )}
            {row.final && (
              <Badge
                variant='secondary'
                className='h-5 rounded-md border border-emerald-500/25 bg-emerald-500/12 px-1.5 text-[11px] text-emerald-700 dark:border-emerald-400/30 dark:bg-emerald-500/20 dark:text-emerald-300'
              >
                {row.final}
              </Badge>
            )}
            {row.detail && (
              <span className={ROUTE_DETAIL_CLASS[row.tone]}>{row.detail}</span>
            )}
          </div>
        </li>
      ))}
    </ol>
  )
}

interface RouteSectionProps {
  other: LogOtherData | null
  model: string
  group?: string
  billed: boolean
  isAdmin: boolean
}

export function GroupRoutePopover(
  props: RouteSectionProps & { group: string }
) {
  const { t } = useTranslation()
  const title = t('usageLogs.route.title')

  return (
    <Popover>
      <PopoverTrigger
        aria-label={`${props.group} · ${title}`}
        className='text-muted-foreground hover:bg-accent hover:text-accent-foreground active:bg-accent data-popup-open:bg-accent data-popup-open:text-accent-foreground focus-visible:ring-ring/40 -my-0.5 -ms-1.5 -me-1 min-w-0 truncate rounded-md px-1.5 py-0.5 transition-colors outline-none select-none focus-visible:ring-2'
      >
        {props.group}
      </PopoverTrigger>
      <PopoverContent
        aria-label={title}
        align='start'
        sideOffset={6}
        className='block max-h-[min(65dvh,var(--available-height))] w-[26rem] max-w-[calc(100vw-2rem)] overflow-y-auto overscroll-contain rounded-xl p-0'
      >
        <RouteSection {...props} showGroupFallback />
      </PopoverContent>
    </Popover>
  )
}

export function RouteSection(
  props: RouteSectionProps & { showGroupFallback?: boolean }
) {
  const { t } = useTranslation()
  const groups = props.other?.group_route
  const channels = props.isAdmin
    ? props.other?.admin_info?.channel_route
    : undefined
  const decision = props.isAdmin
    ? props.other?.admin_info?.route_decision
    : undefined
  const rows: RouteRow[] = []
  if (Array.isArray(groups)) {
    for (const step of groups) {
      if (!step?.reason) continue
      const reason = groupReason(t, step, props.model)
      rows.push({
        name: step.group,
        detail: step.ratio == null ? reason : `${reason} · ${step.ratio}×`,
        tone: getGroupStepTone(step.reason),
      })
    }
  }
  // Older logs may only have the combination and the actual group. Never
  // reconstruct historical decisions using today's group configuration.
  if (!rows.length && props.other?.group_combination) {
    rows.push({
      name: props.other.group_combination,
      detail: t('Group combinations'),
      tone: 'info',
    })
  }
  const channelRows: RouteRow[] = []
  if (Array.isArray(channels)) {
    const validChannels = channels.filter((step) => Boolean(step?.reason))
    validChannels.forEach((step, index) => {
      channelRows.push({
        name: step.channel
          ? [`#${step.channel}`, step.group].filter(Boolean).join(' · ')
          : undefined,
        detail: [
          step.attempt && t('usageLogs.route.attempt', { n: step.attempt }),
          channelReason(t, step),
        ]
          .filter(Boolean)
          .join(' · '),
        tone: getChannelStepTone(step, index === validChannels.length - 1),
      })
    })
  }
  const hasRoute = rows.length > 0 || channelRows.length > 0
  if (!hasRoute && !(props.showGroupFallback && props.group)) return null
  if (props.group) {
    const final = props.billed
      ? t('usageLogs.route.billingGroup')
      : t('usageLogs.route.actualGroup')
    const last = rows[rows.length - 1]
    if (last?.name === props.group) {
      last.final = final
      last.tone = 'success'
    } else {
      rows.push({ name: props.group, detail: '', final, tone: 'success' })
    }
  }
  return (
    <DetailSection
      icon={<Route className='size-3.5' />}
      label={t('usageLogs.route.title')}
      bodyClassName='flex flex-col gap-3'
    >
      {rows.length > 0 && <Timeline rows={rows} />}
      {channelRows.length > 0 && (
        <div
          className={cn(
            'flex min-w-0 flex-col gap-2',
            rows.length > 0 && 'border-border/60 border-t pt-3'
          )}
        >
          <h4 className='text-foreground flex items-center gap-1.5 text-xs font-semibold'>
            {t('usageLogs.route.channels')}
            <Badge
              variant='outline'
              className='border-border/80 bg-muted/35 h-4.5 rounded-md px-1.5 text-[10px]'
            >
              {t('Admin')}
            </Badge>
          </h4>
          {decision && (
            <div className='flex flex-wrap gap-1.5'>
              {decision.session_locked && (
                <Badge variant='outline'>{t('usageLogs.route.locked')}</Badge>
              )}
              {decision.rate_limit_group && (
                <Badge variant='secondary'>
                  {t('usageLogs.route.limitGroup', {
                    group: decision.rate_limit_group,
                  })}
                </Badge>
              )}
              {decision.max_attempts && (
                <Badge variant='secondary'>
                  {t('usageLogs.route.maxAttempts', {
                    n: decision.max_attempts,
                  })}
                </Badge>
              )}
            </div>
          )}
          <Timeline rows={channelRows} />
        </div>
      )}
    </DetailSection>
  )
}
