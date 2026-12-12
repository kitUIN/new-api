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
  Mail,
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
  resolveAccountStatus,
  usageTone,
  type ResolvedAccountStatus,
  type SubscriptionTierTone,
} from './lib'
import type { UsageAccount, UsageWindow } from './types'

const TIER_STYLES: Record<SubscriptionTierTone, string> = {
  platinum:
    'border-violet-500/30 bg-violet-500/12 text-violet-700 dark:border-violet-400/30 dark:bg-violet-400/15 dark:text-violet-300',
  gold: 'border-amber-500/35 bg-amber-500/12 text-amber-800 dark:border-amber-400/30 dark:bg-amber-400/15 dark:text-amber-300',
  sapphire:
    'border-sky-500/30 bg-sky-500/12 text-sky-700 dark:border-sky-400/30 dark:bg-sky-400/15 dark:text-sky-300',
  emerald:
    'border-emerald-500/30 bg-emerald-500/12 text-emerald-700 dark:border-emerald-400/30 dark:bg-emerald-400/15 dark:text-emerald-300',
  indigo:
    'border-indigo-500/30 bg-indigo-500/12 text-indigo-700 dark:border-indigo-400/30 dark:bg-indigo-400/15 dark:text-indigo-300',
  neutral: 'border-border bg-muted/70 text-muted-foreground',
}

type StatusStyle = {
  pill: string
  dot: string
  i18nKey?: string
}

const STATUS_STYLES: Record<ResolvedAccountStatus['kind'], StatusStyle> = {
  normal: {
    pill: 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:border-emerald-400/25 dark:bg-emerald-400/12 dark:text-emerald-300',
    dot: 'bg-emerald-500 dark:bg-emerald-400',
    i18nKey: 'upstreamUsage.status.normal',
  },
  rate_limited: {
    pill: 'border-amber-500/30 bg-amber-500/12 text-amber-800 dark:border-amber-400/30 dark:bg-amber-400/15 dark:text-amber-300',
    dot: 'bg-amber-500 dark:bg-amber-400',
    i18nKey: 'upstreamUsage.status.rateLimited',
  },
  overloaded: {
    pill: 'border-amber-500/30 bg-amber-500/12 text-amber-800 dark:border-amber-400/30 dark:bg-amber-400/15 dark:text-amber-300',
    dot: 'bg-amber-500 dark:bg-amber-400',
    i18nKey: 'upstreamUsage.status.overloaded',
  },
  exhausted: {
    pill: 'border-rose-500/30 bg-rose-500/10 text-rose-700 dark:border-rose-400/30 dark:bg-rose-400/15 dark:text-rose-300',
    dot: 'bg-rose-500 dark:bg-rose-400',
    i18nKey: 'upstreamUsage.status.exhausted',
  },
  expired: {
    pill: 'border-rose-500/30 bg-rose-500/10 text-rose-700 dark:border-rose-400/30 dark:bg-rose-400/15 dark:text-rose-300',
    dot: 'bg-rose-500 dark:bg-rose-400',
    i18nKey: 'upstreamUsage.status.expired',
  },
  error: {
    pill: 'border-destructive/30 bg-destructive/10 text-destructive dark:border-destructive/35 dark:bg-destructive/15',
    dot: 'bg-destructive',
    i18nKey: 'upstreamUsage.status.error',
  },
  unavailable: {
    pill: 'border-destructive/30 bg-destructive/10 text-destructive dark:border-destructive/35 dark:bg-destructive/15',
    dot: 'bg-destructive',
    i18nKey: 'upstreamUsage.status.unavailable',
  },
  paused: {
    pill: 'border-border bg-muted/70 text-muted-foreground',
    dot: 'bg-muted-foreground/70',
    i18nKey: 'upstreamUsage.status.paused',
  },
  disabled: {
    pill: 'border-border bg-muted/70 text-muted-foreground',
    dot: 'bg-muted-foreground/70',
    i18nKey: 'upstreamUsage.status.disabled',
  },
  custom: {
    pill: 'border-border bg-muted/70 text-foreground',
    dot: 'bg-muted-foreground',
  },
}

function WindowDetails(props: {
  label: string
  kind: 'five_hour' | 'seven_day'
  window: UsageWindow | null | undefined
}) {
  const { t, i18n } = useTranslation()
  const window = props.window
  if (!window || !Number.isFinite(window.utilization)) return null

  const remaining = Math.min(100, Math.max(0, 100 - window.utilization))
  const tone = usageTone(remaining)
  const stats = window.window_stats
  const estimate = estimateUsageCapacity(window)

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
    ? formatResetCountdown(reset.valueOf(), Date.now())
    : '—'
  const resetTooltip = `${t('upstreamUsage.resetsAt')}: ${
    hasValidReset ? reset.format('YYYY-MM-DD HH:mm:ss') : '—'
  }`

  const windowReqPart =
    stats && Number.isFinite(stats.requests)
      ? ` · ${t('upstreamUsage.requests')}: ${stats.requests.toLocaleString(i18n.language)}`
      : ''
  const usedLabel = `${t('upstreamUsage.usedAmount')}: ${money(stats?.cost)} / ${tokens(stats?.tokens)} Tokens${windowReqPart}`
  const estimatedLabel = `${t('upstreamUsage.estimatedAmount')}: ${money(estimate?.cost)} / ${tokens(estimate?.tokens)} Tokens. ${t('upstreamUsage.estimateHint')}`
  const WindowIcon = props.kind === 'five_hour' ? Clock : CalendarDays

  return (
    <section className='bg-muted/25 border-border/60 space-y-2 rounded-lg border p-2.5 text-xs tabular-nums'>
      <div className='flex items-center justify-between gap-2'>
        <span className='text-foreground inline-flex items-center gap-1.5 font-medium'>
          <WindowIcon
            aria-hidden='true'
            className='text-muted-foreground size-3.5 shrink-0'
            strokeWidth={1.75}
          />
          {props.label}
        </span>
        <div className='flex items-center gap-2'>
          {hasValidReset && (
            <span
              className='bg-background/80 border-border/60 text-muted-foreground inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] whitespace-nowrap'
              title={resetTooltip}
            >
              <RotateCcw
                aria-hidden='true'
                className='size-2.5 shrink-0 opacity-75'
                strokeWidth={1.75}
              />
              <span className='sr-only'>{t('upstreamUsage.resetsAt')}: </span>
              {resetLabel}
            </span>
          )}
          <span className='text-muted-foreground inline-flex items-baseline gap-1 whitespace-nowrap'>
            <span className='text-[11px]'>
              {t('upstreamUsage.remainingLabel')}
            </span>
            <strong className={cn('font-mono text-sm font-bold', tone.text)}>
              {Number(remaining.toFixed(1))}%
            </strong>
          </span>
        </div>
      </div>

      <div
        role='progressbar'
        aria-label={`${props.label} · ${t('upstreamUsage.remainingLabel')}`}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={remaining}
        className='bg-muted/80 h-2 overflow-hidden rounded-full'
      >
        <div
          className={cn(
            'h-full rounded-full transition-[width] duration-300 motion-reduce:transition-none',
            tone.bar
          )}
          style={{ width: `${remaining}%` }}
        />
      </div>

      <div className='grid grid-cols-2 gap-2 pt-0.5'>
        <div
          className='min-w-0 space-y-0.5'
          title={usedLabel}
          aria-label={usedLabel}
        >
          <div className='text-muted-foreground flex items-center gap-1 text-[11px]'>
            <ChartNoAxesCombined
              aria-hidden='true'
              className='size-3 shrink-0 text-blue-500 dark:text-blue-400'
              strokeWidth={1.75}
            />
            <span className='truncate'>{t('upstreamUsage.usedShort')}</span>
          </div>
          <div className='truncate font-mono text-xs'>
            <span className='text-foreground font-semibold'>
              {money(stats?.cost)}
            </span>
            <span className='text-muted-foreground/60 mx-1'>/</span>
            <span className='text-muted-foreground'>
              {tokens(stats?.tokens)}
            </span>
          </div>
        </div>

        <div
          className='min-w-0 space-y-0.5 text-right'
          title={estimatedLabel}
          aria-label={estimatedLabel}
        >
          <div className='text-muted-foreground flex items-center justify-end gap-1 text-[11px]'>
            <TrendingUp
              aria-hidden='true'
              className='size-3 shrink-0 text-violet-500 dark:text-violet-400'
              strokeWidth={1.75}
            />
            <span className='truncate'>
              {t('upstreamUsage.estimatedShort')}
            </span>
          </div>
          <div className='truncate font-mono text-xs'>
            <span className='text-foreground/90 font-medium'>
              {money(estimate?.cost)}
            </span>
            <span className='text-muted-foreground/60 mx-1'>/</span>
            <span className='text-muted-foreground'>
              {tokens(estimate?.tokens)}
            </span>
          </div>
        </div>
      </div>
    </section>
  )
}

export function UsageDetails(props: {
  account: UsageAccount
  baseURL?: string
  variant?: 'card' | 'embedded'
}) {
  const { t, i18n } = useTranslation()
  const account = props.account
  const variant = props.variant ?? 'card'

  const maskedEmail = maskEmail(account.email)
  const tier = parseSubscriptionTier(account.subscription_tier)
  const resolvedStatus = resolveAccountStatus(account)
  const statusStyle = STATUS_STYLES[resolvedStatus.kind]
  const statusLabel =
    resolvedStatus.kind === 'custom'
      ? resolvedStatus.rawLabel
      : statusStyle.i18nKey
        ? t(statusStyle.i18nKey)
        : ''

  const hasTotalRequests =
    typeof account.total_requests === 'number' &&
    Number.isFinite(account.total_requests) &&
    account.total_requests >= 0
  const expiryInfo = getSubscriptionExpiryInfo(
    account.subscription_expires_at,
    Date.now()
  )
  const hasMetaStrip = hasTotalRequests || expiryInfo !== null

  const updatedAt = account.usage?.updated_at
    ? dayjs(account.usage.updated_at)
    : null
  const hasUpdatedAt = Boolean(updatedAt && updatedAt.isValid())
  const hasFetchedAt = account.fetched_at > 0

  return (
    <article
      className={cn(
        'space-y-3',
        variant === 'card' &&
          'bg-card/70 border-border/70 rounded-xl border p-3.5 shadow-2xs'
      )}
    >
      <header className='flex items-start justify-between gap-2.5'>
        <div className='min-w-0 flex-1 space-y-1'>
          <div className='flex flex-wrap items-center gap-1.5'>
            {maskedEmail ? (
              <>
                <span
                  className='text-foreground inline-flex min-w-0 items-center gap-1.5 font-mono text-xs font-semibold'
                  title={maskedEmail}
                >
                  <Mail
                    aria-hidden='true'
                    className='text-muted-foreground size-3.5 shrink-0'
                    strokeWidth={1.75}
                  />
                  <span className='truncate'>{maskedEmail}</span>
                </span>
                <span className='bg-muted/70 text-muted-foreground shrink-0 rounded px-1.5 py-0.5 font-mono text-[10px] leading-none tabular-nums'>
                  #{account.account_id}
                </span>
              </>
            ) : (
              <span className='text-foreground font-mono text-xs font-semibold tabular-nums'>
                {t('upstreamUsage.accountLabel', { id: account.account_id })}
              </span>
            )}
            {tier && (
              <span
                className={cn(
                  'inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] leading-none font-semibold tracking-tight',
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

          {props.baseURL && (
            <p
              className='text-muted-foreground flex items-center gap-1 truncate text-[11px]'
              title={props.baseURL}
            >
              <Globe
                aria-hidden='true'
                className='size-3 shrink-0 opacity-70'
                strokeWidth={1.75}
              />
              <span className='truncate'>{props.baseURL}</span>
            </p>
          )}
        </div>

        <span
          className={cn(
            'inline-flex shrink-0 items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] leading-tight font-medium whitespace-nowrap',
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

      {hasMetaStrip && (
        <div
          className={cn(
            'bg-muted/30 border-border/60 grid gap-2.5 rounded-lg border px-2.5 py-2 text-xs tabular-nums',
            hasTotalRequests && expiryInfo ? 'grid-cols-2' : 'grid-cols-1'
          )}
        >
          {hasTotalRequests && (
            <div
              className='min-w-0 space-y-0.5'
              title={`${t('upstreamUsage.totalRequests')}: ${Math.round(account.total_requests!).toLocaleString(i18n.language)}`}
            >
              <div className='text-muted-foreground flex items-center gap-1 text-[11px]'>
                <Activity
                  aria-hidden='true'
                  className='size-3 shrink-0 opacity-75'
                  strokeWidth={1.75}
                />
                <span className='truncate'>
                  {t('upstreamUsage.totalRequests')}
                </span>
              </div>
              <div className='text-foreground truncate font-mono text-xs font-semibold'>
                {formatCompactCount(account.total_requests, i18n.language)}
              </div>
            </div>
          )}

          {expiryInfo && (
            <div
              className={cn(
                'min-w-0 space-y-0.5',
                hasTotalRequests && 'border-border/50 border-l pl-2.5'
              )}
              title={`${t('upstreamUsage.subscriptionExpires')}: ${dayjs(expiryInfo.timestampMs).format('YYYY-MM-DD HH:mm:ss')}`}
            >
              <div className='text-muted-foreground flex items-center gap-1 text-[11px]'>
                <CalendarClock
                  aria-hidden='true'
                  className={cn(
                    'size-3 shrink-0',
                    expiryInfo.state === 'expired'
                      ? 'text-rose-500 dark:text-rose-400'
                      : expiryInfo.state === 'expiringSoon'
                        ? 'text-amber-500 dark:text-amber-400'
                        : 'opacity-75'
                  )}
                  strokeWidth={1.75}
                />
                <span className='truncate'>
                  {t('upstreamUsage.subscriptionExpires')}
                </span>
              </div>
              <div className='flex flex-wrap items-baseline gap-x-1.5 gap-y-0.5'>
                <span className='text-foreground font-mono text-xs font-semibold'>
                  {dayjs(expiryInfo.timestampMs).format('YYYY-MM-DD')}
                </span>
                <span
                  className={cn(
                    'text-[11px] font-medium whitespace-nowrap',
                    expiryInfo.state === 'expired'
                      ? 'text-rose-600 dark:text-rose-400'
                      : expiryInfo.state === 'expiringSoon'
                        ? 'text-amber-700 dark:text-amber-400'
                        : 'text-muted-foreground'
                  )}
                >
                  {expiryInfo.state === 'expired'
                    ? t('upstreamUsage.subscriptionExpired')
                    : expiryInfo.daysRemaining === 0
                      ? t('upstreamUsage.subscriptionExpiresToday')
                      : t('upstreamUsage.subscriptionExpiresInDays', {
                          days: expiryInfo.daysRemaining,
                        })}
                </span>
              </div>
            </div>
          )}
        </div>
      )}

      {!account.available && (
        <div
          role='alert'
          className='border-destructive/25 bg-destructive/8 text-destructive flex items-start gap-2 rounded-lg border px-2.5 py-2 text-xs'
        >
          <AlertCircle
            aria-hidden='true'
            className='mt-0.5 size-3.5 shrink-0'
            strokeWidth={1.75}
          />
          <div className='min-w-0 space-y-0.5'>
            <p className='font-medium break-words'>
              {t('upstreamUsage.unavailable')}
              {account.last_error && ` · ${account.last_error}`}
            </p>
            {account.usage && (
              <p className='text-muted-foreground text-[11px]'>
                {t('upstreamUsage.lastKnown')}
              </p>
            )}
          </div>
        </div>
      )}

      {account.usage && (
        <div className={cn('space-y-2', !account.available && 'opacity-75')}>
          <WindowDetails
            kind='five_hour'
            label={t('upstreamUsage.fiveHourLimit')}
            window={account.usage.five_hour}
          />
          <WindowDetails
            kind='seven_day'
            label={t('upstreamUsage.weeklyLimit')}
            window={account.usage.seven_day}
          />
        </div>
      )}

      {(hasUpdatedAt || hasFetchedAt) && (
        <footer className='border-border/50 text-muted-foreground flex flex-wrap items-center justify-between gap-x-3 gap-y-1 border-t pt-2 text-[11px] tabular-nums'>
          {hasUpdatedAt && updatedAt && (
            <span
              className='inline-flex items-center gap-1 whitespace-nowrap'
              title={`${t('upstreamUsage.updatedAt')}: ${updatedAt.format('YYYY-MM-DD HH:mm:ss')}`}
            >
              <Clock
                aria-hidden='true'
                className='size-3 shrink-0 opacity-70'
                strokeWidth={1.75}
              />
              <span>{t('upstreamUsage.updatedAt')}:</span>
              <time dateTime={updatedAt.toISOString()}>
                {updatedAt.format('MM-DD HH:mm')}
              </time>
            </span>
          )}
          {hasFetchedAt && (
            <span
              className='inline-flex items-center gap-1 whitespace-nowrap'
              title={`${t('upstreamUsage.fetchedAt')}: ${dayjs.unix(account.fetched_at).format('YYYY-MM-DD HH:mm:ss')}`}
            >
              <RefreshCw
                aria-hidden='true'
                className='size-3 shrink-0 opacity-70'
                strokeWidth={1.75}
              />
              <span>{t('upstreamUsage.fetchedAt')}:</span>
              <time dateTime={dayjs.unix(account.fetched_at).toISOString()}>
                {dayjs.unix(account.fetched_at).format('MM-DD HH:mm')}
              </time>
            </span>
          )}
        </footer>
      )}
    </article>
  )
}
