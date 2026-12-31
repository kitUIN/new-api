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
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertCircle,
  ChartNoAxesCombined,
  Clock,
  Gauge,
  KeyRound,
  LogIn,
  Network,
  RefreshCw,
  SlidersHorizontal,
  ShieldAlert,
  ShieldCheck,
  Ticket,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import dayjs from '@/lib/dayjs'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { SearchInput } from '@/components/search-input'
import { CodexUsageDialog } from '@/features/channels/components/dialogs/codex-usage-dialog'
import { AccountGroupBindings } from './account-group-bindings'
import { AccountGroupsDialog } from './account-groups-dialog'
import {
  localAccountUsage,
  parseTimestampMs,
  projectWindowUsage,
  type ResolvedAccountStatus,
} from './lib'
import {
  accountUsage,
  getLocalWindowStats,
  openAIAccountsKey,
  openAIWindowStatsKey,
  proxiesKey,
  listProxies,
  removeAccount,
  renewAccount,
  type LocalAccount,
  type OpenAIChannelSummary,
} from './openai-api'
import { OpenAIChannelDialog } from './openai-channel-dialog'
import { AccountProxyDialog } from './openai-proxy-choice'
import { OpenAIQuotaDialog } from './openai-quota-dialog'
import { OpenAIResetDialog } from './openai-reset-dialog'
import { UsageBattery } from './usage-battery'
import {
  DETAIL_BLOCK,
  SubscriptionExpiry,
  UsageHeader,
  UsageTimestamps,
  UsageWindows,
} from './usage-details'
import { UsageProgress } from './usage-progress'
import { useUsageClock } from './use-usage-clock'

function dateLabel(at: number) {
  return dayjs.unix(at).format('YYYY-MM-DD HH:mm:ss')
}

function resolveOpenAIStatus(
  account: LocalAccount,
  now: number,
  proxyDisabled: boolean
): ResolvedAccountStatus {
  const nowSec = now / 1000
  if (account.reauth_required) return { kind: 'error' }
  if (account.expires_at <= nowSec) return { kind: 'expired' }
  if (account.limited_until > nowSec) return { kind: 'rate_limited' }
  if (proxyDisabled || account.retry_after > nowSec) return { kind: 'paused' }
  if (account.refresh_failed) return { kind: 'error' }
  return { kind: 'normal' }
}

export function OpenAIAccounts(props: {
  accounts: LocalAccount[]
  models: string[]
  onAuthorize: (account?: LocalAccount) => void
  recent?: number
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const now = useUsageClock()
  const [search, setSearch] = useState('')
  const [creating, setCreating] = useState<LocalAccount>()
  const [binding, setBinding] = useState<LocalAccount>()
  const [quota, setQuota] = useState<LocalAccount>()
  const [resetting, setResetting] = useState<LocalAccount>()
  const [deleting, setDeleting] = useState<LocalAccount>()
  const [changingProxy, setChangingProxy] = useState<LocalAccount>()
  const proxies = useQuery({ queryKey: proxiesKey, queryFn: listProxies })
  const stats = useQuery({
    queryKey: openAIWindowStatsKey,
    queryFn: getLocalWindowStats,
    enabled: props.accounts.some(
      (account) =>
        Date.parse(account.usage?.five_hour?.resets_at ?? '') > now ||
        Date.parse(account.usage?.seven_day?.resets_at ?? '') > now
    ),
    refetchInterval: 30_000,
    staleTime: 10_000,
    retry: false,
  })
  const invalidateUsage = () => {
    void client.invalidateQueries({ queryKey: openAIAccountsKey, exact: true })
    void client.invalidateQueries({ queryKey: openAIWindowStatsKey })
  }
  const invalidate = () =>
    client.invalidateQueries({ queryKey: openAIAccountsKey })
  const refresh = useMutation({
    mutationFn: renewAccount,
    onSuccess: () => {
      toast.success(t('openaiAccount.refreshed'))
    },
    onSettled: invalidate,
  })
  const remove = useMutation({
    mutationFn: removeAccount,
    onSuccess: () => {
      setDeleting(undefined)
      void client.invalidateQueries({ queryKey: proxiesKey })
      void invalidate()
    },
  })
  const [viewing, setViewing] = useState<LocalAccount>()
  const usage = useQuery({
    queryKey: [...openAIAccountsKey, 'usage', viewing?.id],
    queryFn: () => accountUsage(viewing!.id),
    enabled: Boolean(viewing),
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  const keyword = search.trim().toLowerCase()
  const accounts = props.accounts.filter((a) =>
    [
      a.id,
      a.name,
      a.email,
      a.account_id,
      a.user_id,
      a.usage?.seven_day?.window_id ?? '',
      ...(a.channels ?? []).map((c) => c.name),
    ].some((v) => String(v).toLowerCase().includes(keyword))
  )
  if (props.recent)
    accounts.sort(
      (a, b) => Number(b.id === props.recent) - Number(a.id === props.recent)
    )
  if (!props.accounts.length)
    return (
      <div className='flex flex-col items-center gap-3 rounded-xl border border-dashed px-4 py-12 text-center'>
        <p className='text-muted-foreground'>{t('openaiAccount.empty')}</p>
        <Button variant='outline' onClick={() => props.onAuthorize()}>
          {t('openaiAccount.add')}
        </Button>
      </div>
    )
  return (
    <>
      <div className='flex flex-wrap items-center gap-3'>
        <SearchInput
          className='w-full sm:w-80'
          placeholder={t('openaiAccount.search')}
          aria-label={t('openaiAccount.search')}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        <span className='text-muted-foreground text-xs' role='status'>
          {t('upstreamUsage.accountCount', { count: accounts.length })}
        </span>
      </div>
      {!accounts.length && (
        <p className='text-muted-foreground py-8 text-center'>
          {t('No results found')}
        </p>
      )}
      <TooltipProvider delay={150}>
        <div className='grid grid-cols-[repeat(auto-fill,minmax(min(100%,25rem),1fr))] gap-4'>
          {accounts.map((account) => {
            const proxy = proxies.data?.find((p) => p.id === account.proxy_id)
            const proxyDisabled = proxy?.enabled === false
            const nowSec = now / 1000
            const expired = account.expires_at <= nowSec
            const cooling = account.retry_after > nowSec
            const limited = account.limited_until > nowSec
            const blockingNew =
              !limited && (account.new_sessions_blocked_until ?? 0) > nowSec
            const snapshot = localAccountUsage(
              account.usage,
              now,
              stats.data?.[account.id]
            )
            const linked = Boolean(account.channels?.length)
            const tokenExpiryLabel = dayjs
              .unix(account.expires_at)
              .format('YYYY-MM-DD HH:mm')
            const tokenExpiryTitle = `${t('openaiAccount.expires')}: ${tokenExpiryLabel}`
            const busy =
              account.reset.busy_until > nowSec ||
              (refresh.isPending && refresh.variables === account.id) ||
              (usage.isFetching && viewing?.id === account.id)
            return (
              <section
                key={account.id}
                className='bg-card flex min-w-0 flex-col overflow-hidden rounded-xl border shadow-xs'
              >
                <div className='text-muted-foreground flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5 text-xs tabular-nums'>
                  <div className='flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1'>
                    <span>
                      {t('upstreamUsage.localId')}{' '}
                      <strong className='text-foreground'>#{account.id}</strong>
                    </span>
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <button
                            type='button'
                            className={cn(
                              'inline-flex size-4 cursor-default items-center justify-center rounded-sm transition-colors focus-visible:ring-1 focus-visible:outline-none',
                              expired
                                ? 'text-destructive'
                                : 'text-muted-foreground hover:text-foreground'
                            )}
                            aria-label={tokenExpiryTitle}
                            title={tokenExpiryTitle}
                          />
                        }
                      >
                        <KeyRound
                          aria-hidden='true'
                          className='size-3 shrink-0'
                          strokeWidth={1.75}
                        />
                      </TooltipTrigger>
                      <TooltipContent>
                        <span>
                          {t('openaiAccount.expires')}:{' '}
                          <span className='font-mono'>{tokenExpiryLabel}</span>
                        </span>
                      </TooltipContent>
                    </Tooltip>
                    {account.disable_training && (
                      <span
                        className={cn(
                          'inline-flex items-center gap-1 text-[11px]',
                          account.privacy_mode === 'training_off'
                            ? 'text-emerald-700 dark:text-emerald-400'
                            : 'text-destructive'
                        )}
                        title={
                          account.privacy_mode === 'training_off'
                            ? t('openaiAccount.trainingOff')
                            : t('openaiAccount.trainingUnconfirmed')
                        }
                      >
                        {account.privacy_mode === 'training_off' ? (
                          <ShieldCheck
                            aria-hidden='true'
                            className='size-3 shrink-0'
                          />
                        ) : (
                          <ShieldAlert
                            aria-hidden='true'
                            className='size-3 shrink-0'
                          />
                        )}
                        <span className='sr-only'>
                          {account.privacy_mode === 'training_off'
                            ? t('openaiAccount.trainingOff')
                            : t('openaiAccount.trainingUnconfirmed')}
                        </span>
                      </span>
                    )}
                  </div>
                  {snapshot && <UsageBattery inline usage={snapshot} />}
                </div>

                <div className='flex flex-1 flex-col gap-3 px-4 py-3.5'>
                  <UsageHeader
                    variant='embedded'
                    name={account.name}
                    email={account.email}
                    accountId={account.account_id}
                    tier={account.plan_type}
                    status={resolveOpenAIStatus(account, now, proxyDisabled)}
                  />

                  {(account.reauth_required ||
                    account.refresh_failed ||
                    (cooling && !account.reauth_required) ||
                    limited) && (
                    <div className='space-y-1.5 text-xs'>
                      {account.reauth_required && (
                        <p
                          role='alert'
                          className='bg-destructive/10 text-destructive flex items-start gap-1.5 rounded-md px-2.5 py-1.5'
                        >
                          <AlertCircle
                            aria-hidden='true'
                            className='mt-0.5 size-3.5 shrink-0'
                          />
                          <span>{t('openaiAccount.revoked')}</span>
                        </p>
                      )}
                      {account.refresh_failed && (
                        <p
                          role='alert'
                          className='bg-destructive/10 text-destructive flex items-start gap-1.5 rounded-md px-2.5 py-1.5'
                        >
                          <AlertCircle
                            aria-hidden='true'
                            className='mt-0.5 size-3.5 shrink-0'
                          />
                          <span>{t('openaiAccount.refreshFailed')}</span>
                        </p>
                      )}
                      {cooling && !account.reauth_required && (
                        <p
                          role='status'
                          className='flex items-start gap-1.5 rounded-md bg-amber-500/10 px-2.5 py-1.5 text-amber-800 dark:bg-amber-400/15 dark:text-amber-300'
                        >
                          <Clock
                            aria-hidden='true'
                            className='mt-0.5 size-3.5 shrink-0'
                          />
                          <span>
                            {t('openaiAccount.cooldown', {
                              time: dayjs
                                .unix(account.retry_after)
                                .format('HH:mm:ss'),
                            })}
                          </span>
                        </p>
                      )}
                      {limited && (
                        <p
                          role='status'
                          className='flex items-start gap-1.5 rounded-md bg-amber-500/10 px-2.5 py-1.5 text-amber-800 dark:bg-amber-400/15 dark:text-amber-300'
                        >
                          <Clock
                            aria-hidden='true'
                            className='mt-0.5 size-3.5 shrink-0'
                          />
                          <span>
                            {t('openaiAccount.limitedUntil', {
                              time: dayjs
                                .unix(account.limited_until)
                                .format('YYYY-MM-DD HH:mm:ss'),
                            })}
                          </span>
                        </p>
                      )}
                    </div>
                  )}

                  {blockingNew && (
                    <p
                      role='status'
                      className='text-xs text-amber-800 dark:text-amber-300'
                    >
                      {t('openaiQuota.blockNew')} · {t('openaiQuota.continue')}
                    </p>
                  )}
                  <SubscriptionExpiry
                    expiresAt={account.subscription_expires_at}
                    now={now}
                    className={DETAIL_BLOCK}
                  />

                  {snapshot ? (
                    <UsageWindows
                      usage={snapshot}
                      quotaPercent={account.quota_percent}
                      now={now}
                      showWindowId
                    />
                  ) : (
                    <p className='text-muted-foreground text-xs'>
                      {t('upstreamUsage.fetchLocalLimits', {
                        action: t('Usage'),
                      })}
                    </p>
                  )}

                  <div className='space-y-1.5'>
                    <div className='flex flex-wrap items-center gap-1.5 text-[11px] tabular-nums'>
                      <ResetCardChip
                        reset={account.reset}
                        now={now}
                        busy={busy}
                        onOpen={() => setResetting(account)}
                      />
                      <ChannelConcurrency channels={account.channels} />
                      <button
                        type='button'
                        className='border-border/70 bg-muted/40 text-foreground/85 hover:bg-muted inline-flex h-6 max-w-full cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px] font-normal transition-colors disabled:pointer-events-none disabled:opacity-50'
                        disabled={busy}
                        onClick={() => setChangingProxy(account)}
                      >
                        <Network
                          aria-hidden='true'
                          className='size-3 shrink-0 opacity-70'
                        />
                        <span className='truncate'>
                          {t('upstreamProxy.tab')} ·{' '}
                          {proxy?.name ??
                            (account.has_proxy
                              ? t('upstreamProxy.custom')
                              : t('upstreamProxy.default'))}
                        </span>
                        {proxyDisabled && (
                          <span className='text-destructive font-medium'>
                            {t('Disabled')}
                          </span>
                        )}
                      </button>
                    </div>
                    <ResetCardMeta reset={account.reset} now={now} />
                  </div>

                  <UsageTimestamps
                    className='mt-auto'
                    updatedAt={
                      snapshot?.updated_at || account.updated_at || undefined
                    }
                    fetchedAt={account.fetched_at}
                  />
                </div>

                <div className='flex items-center justify-between gap-2 border-t px-4 py-2'>
                  <div className='flex min-w-0 flex-wrap gap-1'>
                    {account.channels?.map((ch) => {
                      const disabled = ch.status != null && ch.status !== 1
                      const chLimit =
                        ch.concurrency_limit == null
                          ? '—'
                          : ch.concurrency_limit === 0
                            ? '∞'
                            : String(ch.concurrency_limit)
                      const chUsed =
                        ch.concurrency_used == null
                          ? '—'
                          : String(ch.concurrency_used)
                      const chTitle =
                        ch.concurrency_used != null ||
                        ch.concurrency_limit != null
                          ? `#${ch.id} · ${ch.name} (${chUsed}/${chLimit})${disabled ? ` · ${t('Disabled')}` : ''}`
                          : ch.name
                      return (
                        <Badge
                          key={ch.id}
                          variant='secondary'
                          className={cn(
                            'max-w-full font-normal',
                            disabled && 'opacity-60'
                          )}
                        >
                          <span className='truncate' title={chTitle}>
                            #{ch.id} · {ch.name}
                            {!disabled && limited && ` · ${t('Rate Limited')}`}
                          </span>
                        </Badge>
                      )
                    })}
                    {!linked && (
                      <span className='text-muted-foreground text-xs'>
                        {t('openaiAccount.unlinked')}
                      </span>
                    )}
                  </div>
                  <Button
                    size='sm'
                    variant='ghost'
                    className='shrink-0'
                    disabled={
                      expired || busy || cooling || account.reauth_required
                    }
                    onClick={() => setCreating(account)}
                  >
                    {t('Create Channel')}
                  </Button>
                </div>

                <AccountGroupBindings
                  groups={account.groups}
                  disabled={busy}
                  onBind={() => setBinding(account)}
                />

                <footer className='bg-muted/20 flex flex-wrap items-center gap-0.5 border-t p-2 sm:gap-1 sm:px-3 max-sm:[&>button]:px-1.5'>
                  <Button
                    size='sm'
                    variant='ghost'
                    disabled={
                      busy ||
                      proxyDisabled ||
                      account.reauth_required ||
                      cooling
                    }
                    onClick={() => setViewing(account)}
                  >
                    <ChartNoAxesCombined aria-hidden='true' />
                    {t('Usage')}
                  </Button>
                  <Button
                    size='sm'
                    variant='ghost'
                    onClick={() => setQuota(account)}
                  >
                    <SlidersHorizontal aria-hidden='true' />
                    {t('openaiQuota.title')} · {account.quota_percent ?? 100}%
                  </Button>
                  <Button
                    size='sm'
                    variant='ghost'
                    disabled={busy || proxyDisabled || account.reauth_required}
                    onClick={() => refresh.mutate(account.id)}
                  >
                    <RefreshCw aria-hidden='true' />
                    {t('Refresh credential')}
                  </Button>
                  <Button
                    size='sm'
                    variant='ghost'
                    disabled={busy}
                    onClick={() => props.onAuthorize(account)}
                  >
                    <LogIn aria-hidden='true' />
                    {t('openaiAccount.reauthorize')}
                  </Button>
                  <Button
                    size='icon-sm'
                    variant='ghost'
                    className='text-destructive ml-auto'
                    aria-label={t('Delete')}
                    title={linked ? t('openaiAccount.inUse') : t('Delete')}
                    disabled={busy || linked}
                    onClick={() => setDeleting(account)}
                  >
                    <Trash2 aria-hidden='true' />
                  </Button>
                  {busy && (
                    <span
                      className='text-muted-foreground text-xs'
                      role='status'
                    >
                      {t('Loading...')}
                    </span>
                  )}
                </footer>
              </section>
            )
          })}
        </div>
      </TooltipProvider>
      {binding && (
        <AccountGroupsDialog
          account={binding}
          onClose={() => setBinding(undefined)}
        />
      )}
      {quota && (
        <OpenAIQuotaDialog
          account={quota}
          onClose={() => setQuota(undefined)}
        />
      )}
      {resetting && (
        <OpenAIResetDialog
          account={resetting}
          now={now}
          onClose={() => {
            setResetting(undefined)
            invalidateUsage()
          }}
        />
      )}
      {changingProxy && (
        <AccountProxyDialog
          account={changingProxy}
          onClose={() => setChangingProxy(undefined)}
        />
      )}
      {creating && (
        <OpenAIChannelDialog
          account={creating}
          models={props.models}
          onClose={() => setCreating(undefined)}
        />
      )}
      <ConfirmDialog
        open={Boolean(deleting)}
        onOpenChange={(open) => {
          if (!open) setDeleting(undefined)
        }}
        title={t('Delete')}
        desc={t('openaiAccount.delete', { name: deleting?.name })}
        destructive
        confirmText={t('Delete')}
        isLoading={remove.isPending}
        handleConfirm={() => {
          if (deleting) remove.mutate(deleting.id)
        }}
      />
      {viewing && !usage.isPending && (
        <CodexUsageDialog
          open
          onOpenChange={(open) => {
            if (!open) {
              setViewing(undefined)
              invalidateUsage()
            }
          }}
          accountName={viewing.name}
          renderBaseProgress={(label, window) => {
            if (
              window.used_percent == null ||
              !Number.isFinite(window.used_percent)
            )
              return null
            const current = Math.max(now, usage.dataUpdatedAt)
            const projection = projectWindowUsage({
              used: window.used_percent,
              durationSeconds: window.limit_window_seconds,
              resetAt: parseTimestampMs(window.reset_at),
              remainingSeconds: window.reset_after_seconds,
              updatedAt: usage.dataUpdatedAt,
              now: current,
            })
            return (
              <UsageProgress
                label={label}
                measure='used'
                value={Math.min(100, Math.max(0, window.used_percent))}
                quotaPercent={viewing.quota_percent}
                now={current}
                projection={projection}
              />
            )
          }}
          response={
            usage.data ?? { success: false, message: usage.error?.message }
          }
          onRefresh={() => void usage.refetch()}
          isRefreshing={usage.isFetching}
        />
      )}
    </>
  )
}

function ResetCardChip(props: {
  reset: LocalAccount['reset']
  now: number
  busy: boolean
  onOpen: () => void
}) {
  const { t } = useTranslation()
  const { reset, now } = props
  const expirations = reset.snapshot?.expires_at.filter((ts) => ts * 1000 > now)
  const balance = reset.snapshot?.balance
  const summaryParts = [t('openaiReset.title')]
  if (expirations) {
    summaryParts.push(t('openaiReset.available', { n: expirations.length }))
    if (expirations.length > 0)
      summaryParts.push(
        `${t('openaiReset.expiry')} ${dateLabel(expirations[0])}`
      )
  }
  if (balance != null)
    summaryParts.push(`${t('openaiReset.balance')} ${balance}`)
  const summary = summaryParts.join(' · ')

  return (
    <button
      type='button'
      title={summary}
      aria-label={`${summary} · ${t('Manage')}`}
      disabled={props.busy}
      onClick={props.onOpen}
      className='border-border/70 bg-muted/40 text-foreground/85 hover:bg-muted inline-flex h-6 cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px] font-normal whitespace-nowrap transition-colors disabled:pointer-events-none disabled:opacity-50'
    >
      <Ticket
        aria-hidden='true'
        className='size-3 shrink-0 opacity-70'
        strokeWidth={1.75}
      />
      <span className='text-muted-foreground'>{t('openaiReset.title')}</span>
      {expirations && (
        <strong className='text-foreground font-mono font-semibold'>
          {expirations.length}
        </strong>
      )}
      {balance != null && (
        <>
          <span className='text-muted-foreground/50' aria-hidden='true'>
            ·
          </span>
          <span className='text-muted-foreground'>
            {t('openaiReset.balanceShort')}
          </span>
          <strong className='text-foreground font-mono font-semibold'>
            {balance}
          </strong>
        </>
      )}
    </button>
  )
}

function ResetCardMeta(props: { reset: LocalAccount['reset']; now: number }) {
  const { t } = useTranslation()
  const { reset, now } = props
  const enabled = reset.five_hour > 0 || reset.seven_day > 0
  const hasMeta =
    enabled ||
    reset.scheduled_at > 0 ||
    reset.busy_until * 1000 > now ||
    Boolean(reset.result)

  if (!hasMeta) return null

  return (
    <div className='text-muted-foreground space-y-0.5 text-[11px]'>
      {enabled && (
        <p>
          {t('openaiReset.auto')} ·{' '}
          {[
            reset.five_hour && `5h ≥ ${reset.five_hour}%`,
            reset.seven_day && `7d ≥ ${reset.seven_day}%`,
          ]
            .filter(Boolean)
            .join(' / ')}
        </p>
      )}
      {reset.scheduled_at > 0 && (
        <p>
          {t('openaiReset.scheduled')} · {dateLabel(reset.scheduled_at)}
        </p>
      )}
      {reset.busy_until * 1000 > now ? (
        <p role='status'>{t('Loading...')}</p>
      ) : (
        reset.result && (
          <p
            role='status'
            className={reset.result === 'success' ? '' : 'text-destructive'}
          >
            {dateLabel(reset.last_at)} · {t(`openaiReset.${reset.source}`)} ·{' '}
            {t(`openaiReset.${reset.result}`, { windows: reset.windows })}
          </p>
        )
      )}
      {enabled && reset.auto_hold && reset.result !== 'unknown' && (
        <p>{t('openaiReset.hold')}</p>
      )}
    </div>
  )
}

function ChannelConcurrency(props: {
  channels: OpenAIChannelSummary[] | null
}) {
  const { t } = useTranslation()
  const channels = props.channels ?? []

  if (!channels.length) {
    const emptyLabel = t('openaiAccount.unlinked')
    return (
      <span
        className='border-border/70 bg-muted/40 text-muted-foreground inline-flex h-6 items-center gap-1 rounded-md border px-2 text-[11px] whitespace-nowrap'
        title={`${t('usageLogs.concurrency')} · ${emptyLabel}`}
      >
        <Gauge
          aria-hidden='true'
          className='size-3 shrink-0 opacity-70'
          strokeWidth={1.75}
        />
        <span>{t('usageLogs.concurrency')}</span>
        <strong className='text-foreground font-mono font-semibold'>—</strong>
      </span>
    )
  }

  const usedKnown = channels.every(
    (ch) => typeof ch.concurrency_used === 'number'
  )
  const totalUsed = usedKnown
    ? channels.reduce((sum, ch) => sum + (ch.concurrency_used ?? 0), 0)
    : null

  const enabled = channels.filter((ch) => ch.status == null || ch.status === 1)
  const limitsKnown =
    enabled.length > 0 &&
    enabled.every((ch) => typeof ch.concurrency_limit === 'number')
  const unlimited =
    limitsKnown && enabled.some((ch) => ch.concurrency_limit === 0)
  const totalLimit = limitsKnown
    ? unlimited
      ? '∞'
      : String(
          enabled.reduce((sum, ch) => sum + (ch.concurrency_limit ?? 0), 0)
        )
    : '—'

  const display =
    totalUsed == null && totalLimit === '—'
      ? '—'
      : `${totalUsed ?? '—'}/${totalLimit}`

  const lines = channels.map((ch) => {
    const used = ch.concurrency_used ?? '—'
    const limit =
      ch.concurrency_limit == null
        ? '—'
        : ch.concurrency_limit === 0
          ? '∞'
          : String(ch.concurrency_limit)
    const disabled = ch.status != null && ch.status !== 1
    return `#${ch.id} · ${ch.name}: ${used}/${limit}${disabled ? ` (${t('Disabled')})` : ''}`
  })

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            className='border-border/70 bg-muted/40 text-foreground/85 inline-flex h-6 cursor-default items-center gap-1 rounded-md border px-2 text-[11px] whitespace-nowrap'
            title={lines.join('\n')}
          />
        }
      >
        <Gauge
          aria-hidden='true'
          className='size-3 shrink-0 opacity-70'
          strokeWidth={1.75}
        />
        <span className='text-muted-foreground'>
          {t('usageLogs.concurrency')}
        </span>
        <strong className='text-foreground font-mono font-semibold'>
          {display}
        </strong>
      </TooltipTrigger>
      <TooltipContent>
        <div className='space-y-0.5 font-mono text-[11px]'>
          {lines.map((line) => (
            <div key={line}>{line}</div>
          ))}
        </div>
      </TooltipContent>
    </Tooltip>
  )
}
