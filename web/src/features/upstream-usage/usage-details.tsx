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
import {
  Activity,
  AlertCircle,
  CalendarClock,
  CalendarDays,
  ChartNoAxesCombined,
  Clock,
  Crown,
  Globe,
  RefreshCw,
  RotateCcw,
  Sparkles,
  TrendingUp,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import dayjs from '@/lib/dayjs'
import { cn } from '@/lib/utils'
import {
  estimateUsageCapacity,
  formatCompactCount,
  formatResetCountdown,
  getSubscriptionExpiryInfo,
  maskEmail,
  parseSubscriptionTier,
  parseTimestampMs,
  projectWindowUsage,
  resolveAccountStatus,
  usageTone,
  type ResolvedAccountStatus,
  type SubscriptionTierTone,
} from './lib'
import type { UsageAccount, UsageWindow } from './types'
import { UsageProgress } from './usage-progress'
import { useUsageClock } from './use-usage-clock'

export const DETAIL_BLOCK =
  'bg-metric-tile rounded-md px-3 text-xs tabular-nums'

const TIER_STYLES: Record<SubscriptionTierTone, string> = {
  platinum:
    'bg-violet-500/10 text-violet-700 ring-1 ring-violet-500/20 ring-inset dark:bg-violet-400/15 dark:text-violet-300 dark:ring-violet-400/25',
  gold: 'bg-amber-500/12 text-amber-800 ring-1 ring-amber-500/25 ring-inset dark:bg-amber-400/15 dark:text-amber-300 dark:ring-amber-400/25',
  sapphire:
    'bg-sky-500/10 text-sky-700 ring-1 ring-sky-500/20 ring-inset dark:bg-sky-400/15 dark:text-sky-300 dark:ring-sky-400/25',
  emerald:
    'bg-emerald-500/10 text-emerald-700 ring-1 ring-emerald-500/20 ring-inset dark:bg-emerald-400/15 dark:text-emerald-300 dark:ring-emerald-400/25',
  indigo:
    'bg-indigo-500/10 text-indigo-700 ring-1 ring-indigo-500/20 ring-inset dark:bg-indigo-400/15 dark:text-indigo-300 dark:ring-indigo-400/25',
  neutral: 'bg-muted text-muted-foreground',
}

type StatusStyle = {
  pill: string
  dot: string
  i18nKey?: string
}

const STATUS_STYLES: Record<ResolvedAccountStatus['kind'], StatusStyle> = {
  normal: {
    pill: 'bg-emerald-500/10 text-emerald-700 dark:bg-emerald-400/15 dark:text-emerald-300',
    dot: 'bg-emerald-500 dark:bg-emerald-400',
    i18nKey: 'upstreamUsage.status.normal',
  },
  rate_limited: {
    pill: 'bg-amber-500/12 text-amber-800 dark:bg-amber-400/15 dark:text-amber-300',
    dot: 'bg-amber-500 dark:bg-amber-400',
    i18nKey: 'upstreamUsage.status.rateLimited',
  },
  overloaded: {
    pill: 'bg-amber-500/12 text-amber-800 dark:bg-amber-400/15 dark:text-amber-300',
    dot: 'bg-amber-500 dark:bg-amber-400',
    i18nKey: 'upstreamUsage.status.overloaded',
  },
  exhausted: {
    pill: 'bg-destructive/10 text-destructive dark:bg-destructive/15',
    dot: 'bg-destructive',
    i18nKey: 'upstreamUsage.status.exhausted',
  },
  expired: {
    pill: 'bg-destructive/10 text-destructive dark:bg-destructive/15',
    dot: 'bg-destructive',
    i18nKey: 'upstreamUsage.status.expired',
  },
  error: {
    pill: 'bg-destructive/10 text-destructive dark:bg-destructive/15',
    dot: 'bg-destructive',
    i18nKey: 'upstreamUsage.status.error',
  },
  unavailable: {
    pill: 'bg-destructive/10 text-destructive dark:bg-destructive/15',
    dot: 'bg-destructive',
    i18nKey: 'upstreamUsage.status.unavailable',
  },
  paused: {
    pill: 'bg-muted text-muted-foreground',
    dot: 'bg-muted-foreground/70',
    i18nKey: 'upstreamUsage.status.paused',
  },
  disabled: {
    pill: 'bg-muted text-muted-foreground',
    dot: 'bg-muted-foreground/70',
    i18nKey: 'upstreamUsage.status.disabled',
  },
  custom: {
    pill: 'bg-muted text-foreground',
    dot: 'bg-muted-foreground',
  },
}

function WindowDetails(props: {
  now: number
  label: string
  kind: 'five_hour' | 'seven_day'
  window: UsageWindow | null | undefined
  updatedAt: string
  quotaPercent?: number
  unavailable?: boolean
}) {
  const { t, i18n } = useTranslation()
  const window = props.window
  if (!window) return null
  if (
    window.utilization_unknown ||
    window.utilization == null ||
    !Number.isFinite(window.utilization)
  ) {
    return (
      <p className='text-muted-foreground text-xs'>
        {props.label} · {t('Unknown')}
      </p>
    )
  }

  const remaining = Math.min(100, Math.max(0, 100 - window.utilization))
  const tone = usageTone(remaining)
  const stats = window.window_stats
  const usedCost = stats?.cost_without_long_context ?? stats?.cost
  const estimate = estimateUsageCapacity(window, usedCost)

  const money = (value: number | undefined) =>
    value !== undefined && Number.isFinite(value)
      ? new Intl.NumberFormat(i18n.language, {
          style: 'currency',
          currency: 'USD',
          currencyDisplay: 'narrowSymbol',
          minimumFractionDigits: 2,
          maximumFractionDigits: 2,
        }).format(value)
      : '—'

  const tokens = (value: number | undefined) => {
    if (value === undefined || !Number.isFinite(value)) return '—'
    // Keep the compact token units consistent with upstream dashboards.
    for (const [unit, divisor] of [
      ['B', 1e9],
      ['M', 1e6],
      ['K', 1e3],
    ] as const) {
      if (value >= divisor) return `${(value / divisor).toFixed(1)}${unit}`
    }
    return Math.round(value).toLocaleString(i18n.language)
  }

  const reset = dayjs(window.resets_at)
  const hasValidReset = Boolean(window.resets_at && reset.isValid())
  const resetLabel = hasValidReset
    ? formatResetCountdown(reset.valueOf(), props.now)
    : '—'
  const resetTooltip = `${t('upstreamUsage.resetsAt')}: ${
    hasValidReset ? reset.format('YYYY-MM-DD HH:mm:ss') : '—'
  }`

  const requests = stats?.requests
  const hasRequests =
    typeof requests === 'number' && Number.isFinite(requests) && requests >= 0
  const requestsValue = hasRequests
    ? formatCompactCount(requests, i18n.language)
    : '—'
  const requestsLabel = `${t('upstreamUsage.requests')}: ${
    hasRequests ? Math.round(requests).toLocaleString(i18n.language) : '—'
  }`
  const priceHint =
    stats?.cost_without_long_context != null
      ? ` ${t('upstreamUsage.standardContextHint')}`
      : ''
  const usedLabel = `${t('upstreamUsage.usedAmount')}: ${money(usedCost)} / ${tokens(stats?.tokens)} Tokens${priceHint}`
  const estimatedLabel = `${t('upstreamUsage.estimatedAmount')}: ${money(estimate?.cost)} / ${tokens(estimate?.tokens)} Tokens. ${t('upstreamUsage.estimateHint')}${priceHint}`
  const WindowIcon = props.kind === 'five_hour' ? Clock : CalendarDays

  return (
    <section className={cn(DETAIL_BLOCK, 'space-y-2 py-2.5')}>
      <div className='flex items-center justify-between gap-2'>
        <div className='flex min-w-0 items-center gap-2'>
          <span className='text-foreground inline-flex items-center gap-1.5 font-medium'>
            <WindowIcon
              aria-hidden='true'
              className='text-foreground/75 size-3.5 shrink-0'
              strokeWidth={1.75}
            />
            {props.label}
          </span>
          {hasValidReset && (
            <span
              className='text-foreground/75 inline-flex items-center gap-1 text-[11px] whitespace-nowrap'
              title={resetTooltip}
            >
              <RotateCcw
                aria-hidden='true'
                className='size-3 shrink-0 opacity-70'
                strokeWidth={1.75}
              />
              <span className='sr-only'>{t('upstreamUsage.resetsAt')}: </span>
              {resetLabel}
            </span>
          )}
        </div>
        <span className='text-foreground/75 inline-flex shrink-0 items-baseline gap-1 whitespace-nowrap'>
          <span className='text-[11px]'>
            {t('upstreamUsage.remainingLabel')}
          </span>
          <strong className={cn('font-mono text-sm font-semibold', tone.text)}>
            {Number(remaining.toFixed(1))}%
          </strong>
        </span>
      </div>

      <UsageProgress
        label={props.label}
        measure='remaining'
        value={remaining}
        quotaPercent={props.quotaPercent}
        now={props.now}
        projection={
          props.unavailable
            ? null
            : projectWindowUsage({
                used: window.utilization,
                durationSeconds:
                  props.kind === 'five_hour' ? 5 * 3600 : 7 * 86400,
                resetAt: hasValidReset ? reset.valueOf() : null,
                remainingSeconds: window.remaining_seconds,
                updatedAt: parseTimestampMs(props.updatedAt),
                now: props.now,
              })
        }
      />

      <div className='grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-start gap-2 pt-0.5'>
        <div
          className='min-w-0 space-y-0.5'
          title={usedLabel}
          aria-label={usedLabel}
        >
          <div className='text-foreground/75 flex items-center gap-1 text-[11px]'>
            <ChartNoAxesCombined
              aria-hidden='true'
              className='size-3 shrink-0 text-blue-600 dark:text-blue-400'
              strokeWidth={1.75}
            />
            <span className='truncate'>{t('upstreamUsage.usedShort')}</span>
          </div>
          <div className='truncate font-mono text-xs'>
            <span className='text-foreground font-semibold'>
              {money(usedCost)}
            </span>
            <span className='text-muted-foreground/50 mx-1'>·</span>
            <span className='text-foreground/75'>{tokens(stats?.tokens)}</span>
          </div>
        </div>

        <div
          className='space-y-0.5 text-center'
          title={requestsLabel}
          aria-label={requestsLabel}
        >
          <div className='text-foreground/75 flex items-center justify-center gap-1 text-[11px]'>
            <Activity
              aria-hidden='true'
              className='size-3 shrink-0 opacity-75'
              strokeWidth={1.75}
            />
            <span className='whitespace-nowrap'>
              {t('upstreamUsage.requests')}
            </span>
          </div>
          <div className='text-foreground font-mono text-xs font-semibold whitespace-nowrap'>
            {requestsValue}
          </div>
        </div>

        <div
          className='min-w-0 space-y-0.5 text-right'
          title={estimatedLabel}
          aria-label={estimatedLabel}
        >
          <div className='text-foreground/75 flex items-center justify-end gap-1 text-[11px]'>
            <TrendingUp
              aria-hidden='true'
              className='size-3 shrink-0 text-violet-600 dark:text-violet-400'
              strokeWidth={1.75}
            />
            <span className='truncate'>
              {t('upstreamUsage.estimatedShort')}
            </span>
          </div>
          <div className='truncate font-mono text-xs'>
            <span className='text-foreground/85 font-medium'>
              {money(estimate?.cost)}
            </span>
            <span className='text-muted-foreground/50 mx-1'>·</span>
            <span className='text-foreground/75'>
              {tokens(estimate?.tokens)}
            </span>
          </div>
        </div>
      </div>
    </section>
  )
}

export function UsageHeader(props: {
  name?: string
  email?: string | null
  accountId: number | string
  tier?: string | null
  status: ResolvedAccountStatus
  baseURL?: string
  variant: 'card' | 'embedded'
}) {
  const { t } = useTranslation()
  const nickname = props.name?.trim()
  const email =
    props.variant === 'embedded' ? props.email : maskEmail(props.email)
  const tier = parseSubscriptionTier(props.tier)
  const resolvedStatus = props.status
  const statusStyle = STATUS_STYLES[resolvedStatus.kind]
  let statusLabel = ''
  if (resolvedStatus.kind === 'custom') statusLabel = resolvedStatus.rawLabel
  else if (statusStyle.i18nKey) statusLabel = t(statusStyle.i18nKey)

  return (
    <header className='flex items-start justify-between gap-2.5'>
      <div className='min-w-0 flex-1 space-y-1'>
        <div className='flex flex-wrap items-center gap-x-2 gap-y-1'>
          <h3
            className='text-foreground max-w-full truncate font-mono text-[13px] font-semibold tracking-tight'
            title={nickname || email || undefined}
          >
            {nickname ||
              email ||
              t('upstreamUsage.accountLabel', { id: props.accountId })}
          </h3>
          {(nickname || email) && props.variant === 'card' && (
            <span className='text-muted-foreground shrink-0 font-mono text-xs tabular-nums'>
              #{props.accountId}
            </span>
          )}
          {tier && (
            <span
              className={cn(
                'inline-flex h-5 shrink-0 items-center gap-1 rounded-full px-2 text-[11px] leading-none font-semibold tracking-tight',
                TIER_STYLES[tier.tone]
              )}
            >
              {tier.premium ? (
                <Crown
                  aria-hidden='true'
                  className='size-3 shrink-0'
                  strokeWidth={1.75}
                />
              ) : (
                <Sparkles
                  aria-hidden='true'
                  className='size-3 shrink-0'
                  strokeWidth={1.75}
                />
              )}
              {tier.label}
            </span>
          )}
        </div>

        {nickname && email && nickname !== email && (
          <p className='text-muted-foreground truncate text-xs' title={email}>
            {email}
          </p>
        )}
        {typeof props.accountId === 'string' && props.accountId && (
          <p
            className='text-muted-foreground/80 truncate font-mono text-[11px] select-all'
            title={props.accountId}
          >
            {props.accountId}
          </p>
        )}
        {props.baseURL && (
          <p
            className='text-muted-foreground flex items-center gap-1 truncate text-xs'
            title={props.baseURL}
          >
            <Globe
              aria-hidden='true'
              className='size-3 shrink-0 opacity-65'
              strokeWidth={1.75}
            />
            <span className='truncate'>{props.baseURL}</span>
          </p>
        )}
      </div>

      <span
        className={cn(
          'inline-flex h-5 shrink-0 items-center gap-1.5 rounded-full px-2 text-[11px] leading-none font-medium whitespace-nowrap',
          statusStyle.pill
        )}
      >
        <span
          aria-hidden='true'
          className={cn('size-1.5 shrink-0 rounded-full', statusStyle.dot)}
        />
        {statusLabel}
      </span>
    </header>
  )
}

export function SubscriptionExpiry(props: {
  expiresAt?: UsageAccount['subscription_expires_at']
  now: number
  className?: string
}) {
  const { t } = useTranslation()
  const expiryInfo = getSubscriptionExpiryInfo(props.expiresAt, props.now)
  if (!expiryInfo) return null

  let expiryLabel: string
  if (expiryInfo.state === 'expired')
    expiryLabel = t('upstreamUsage.subscriptionExpired')
  else if (expiryInfo.daysRemaining === 0)
    expiryLabel = t('upstreamUsage.subscriptionExpiresToday')
  else
    expiryLabel = t('upstreamUsage.subscriptionExpiresInDays', {
      days: expiryInfo.daysRemaining,
    })

  return (
    <div
      className={cn(
        props.className,
        'flex flex-wrap items-center justify-between gap-2 py-2'
      )}
      title={`${t('upstreamUsage.subscriptionExpires')}: ${dayjs(expiryInfo.timestampMs).format('YYYY-MM-DD HH:mm:ss')}`}
    >
      <span className='text-foreground/85 inline-flex items-center gap-1.5 font-medium'>
        <CalendarClock
          aria-hidden='true'
          className={cn(
            'size-3.5 shrink-0',
            expiryInfo.state === 'expired' && 'text-destructive',
            expiryInfo.state === 'expiringSoon' &&
              'text-amber-600 dark:text-amber-400',
            expiryInfo.state === 'active' && 'opacity-75'
          )}
          strokeWidth={1.75}
        />
        {t('upstreamUsage.subscriptionExpires')}
      </span>
      <span className='inline-flex items-baseline gap-1.5 whitespace-nowrap'>
        <span className='text-foreground font-mono font-semibold'>
          {dayjs(expiryInfo.timestampMs).format('YYYY-MM-DD HH:mm')}
        </span>
        <span className='text-muted-foreground/50' aria-hidden='true'>
          ·
        </span>
        <span
          className={cn(
            'text-[11px] font-medium',
            expiryInfo.state === 'expired' && 'text-destructive',
            expiryInfo.state === 'expiringSoon' &&
              'text-amber-700 dark:text-amber-300',
            expiryInfo.state === 'active' && 'text-foreground/75'
          )}
        >
          {expiryLabel}
        </span>
      </span>
    </div>
  )
}

export function UsageWindows(props: {
  usage: UsageAccount['usage']
  quotaPercent?: number
  now: number
  unavailable?: boolean
  lastError?: string
  showWindowId?: boolean
}) {
  const { t } = useTranslation()
  const unavailable = props.unavailable
  const hasWindows = Boolean(props.usage?.five_hour || props.usage?.seven_day)

  return (
    <>
      {(hasWindows || unavailable) && (
        <div className='grid min-w-0 overflow-hidden rounded-md'>
          {hasWindows && props.usage && (
            <div
              aria-hidden={unavailable || undefined}
              className={cn(
                'col-start-1 row-start-1 min-w-0 space-y-2',
                unavailable && 'pointer-events-none blur-[3px] select-none'
              )}
            >
              <WindowDetails
                now={props.now}
                updatedAt={props.usage.updated_at}
                unavailable={unavailable}
                kind='five_hour'
                quotaPercent={unavailable ? undefined : props.quotaPercent}
                label={t('upstreamUsage.fiveHourLimit')}
                window={props.usage.five_hour}
              />
              <WindowDetails
                now={props.now}
                updatedAt={props.usage.updated_at}
                unavailable={unavailable}
                kind='seven_day'
                quotaPercent={unavailable ? undefined : props.quotaPercent}
                label={t('upstreamUsage.weeklyLimit')}
                window={props.usage.seven_day}
              />
            </div>
          )}
          {unavailable && (
            <div
              role='alert'
              className='bg-metric-tile/55 relative col-start-1 row-start-1 flex min-h-24 min-w-0 flex-col items-center justify-center gap-1.5 px-3 py-4 text-center text-xs'
            >
              <strong className='text-foreground flex max-w-full items-center justify-center gap-1.5 text-sm font-bold'>
                <AlertCircle
                  aria-hidden='true'
                  className='text-destructive size-4 shrink-0'
                />
                <span className='min-w-0 [overflow-wrap:anywhere]'>
                  {t('upstreamUsage.unavailable')}
                  {props.lastError && ` · ${props.lastError}`}
                </span>
              </strong>
              {hasWindows && (
                <p className='text-foreground/80'>
                  {t('upstreamUsage.lastKnown')}
                </p>
              )}
            </div>
          )}
        </div>
      )}
      {props.showWindowId && props.usage?.seven_day?.window_id && (
        <div className='text-muted-foreground flex items-baseline gap-2 text-xs'>
          <span className='shrink-0'>{t('dashboardWindows.id')}</span>
          <code className='break-all select-all'>
            {props.usage.seven_day.window_id}
          </code>
        </div>
      )}
    </>
  )
}

export function UsageTimestamps(props: {
  updatedAt?: string | number
  fetchedAt?: number
  className?: string
}) {
  const { t } = useTranslation()
  const updatedAt =
    typeof props.updatedAt === 'number'
      ? dayjs.unix(props.updatedAt)
      : dayjs(props.updatedAt || null)
  const fetchedAt =
    props.fetchedAt && props.fetchedAt > 0 ? dayjs.unix(props.fetchedAt) : null
  if (!updatedAt.isValid() && !fetchedAt) return null
  const updatedLabel =
    typeof props.updatedAt === 'number'
      ? t('Updated')
      : t('upstreamUsage.updatedAt')
  return (
    <div
      className={cn(
        'text-muted-foreground flex flex-wrap items-center justify-between gap-x-3 gap-y-1 pt-0.5 text-[11px] tabular-nums',
        props.className
      )}
    >
      {updatedAt.isValid() && (
        <span
          className='inline-flex items-center gap-1 whitespace-nowrap'
          title={`${updatedLabel}: ${updatedAt.format('YYYY-MM-DD HH:mm:ss')}`}
        >
          <Clock
            aria-hidden='true'
            className='size-3 shrink-0 opacity-65'
            strokeWidth={1.75}
          />
          <span>{updatedLabel}:</span>
          <time dateTime={updatedAt.toISOString()}>
            {updatedAt.format('MM-DD HH:mm')}
          </time>
        </span>
      )}
      {fetchedAt && (
        <span
          className='inline-flex items-center gap-1 whitespace-nowrap'
          title={`${t('upstreamUsage.fetchedAt')}: ${fetchedAt.format('YYYY-MM-DD HH:mm:ss')}`}
        >
          <RefreshCw
            aria-hidden='true'
            className='size-3 shrink-0 opacity-65'
            strokeWidth={1.75}
          />
          <span>{t('upstreamUsage.fetchedAt')}:</span>
          <time dateTime={fetchedAt.toISOString()}>
            {fetchedAt.format('MM-DD HH:mm')}
          </time>
        </span>
      )}
    </div>
  )
}

export function UsageDetails(props: {
  account: UsageAccount
  baseURL?: string
  variant?: 'card' | 'embedded'
}) {
  const { t } = useTranslation()
  const now = useUsageClock()
  const account = props.account
  const variant = props.variant ?? 'card'
  const hasFetchedAt = account.fetched_at > 0
  const unavailable =
    Boolean(account.last_error) || (!account.available && hasFetchedAt)

  return (
    <article className={cn('space-y-3', variant === 'card' && 'px-4 py-3.5')}>
      <UsageHeader
        name={account.name}
        email={account.email}
        accountId={account.account_id}
        tier={account.subscription_tier}
        status={resolveAccountStatus(account)}
        baseURL={props.baseURL}
        variant={variant}
      />
      <SubscriptionExpiry
        expiresAt={account.subscription_expires_at}
        now={now}
        className={DETAIL_BLOCK}
      />
      {!hasFetchedAt && !account.last_error && (
        <p className='text-muted-foreground text-xs'>
          {t('upstreamUsage.syncing')}
        </p>
      )}
      <UsageWindows
        now={now}
        usage={account.usage}
        quotaPercent={account.quota_percent}
        unavailable={unavailable}
        lastError={account.last_error}
        showWindowId={variant === 'embedded'}
      />
      <UsageTimestamps
        updatedAt={account.usage?.updated_at}
        fetchedAt={account.fetched_at}
      />
    </article>
  )
}
