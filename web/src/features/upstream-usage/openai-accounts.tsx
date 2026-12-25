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
  Clock,
  Gauge,
  KeyRound,
  Network,
  Plus,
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
import { Input } from '@/components/ui/input'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { CodexUsageDialog } from '@/features/channels/components/dialogs/codex-usage-dialog'
import { AccountGroupsDialog } from './account-groups-dialog'
import { localAccountUsage, type ResolvedAccountStatus } from './lib'
import {
  accountUsage,
  openAIAccountsKey,
  proxiesKey,
  listProxies,
  removeAccount,
  renewAccount,
  setAccountConcurrency,
  type LocalAccount,
} from './openai-api'
import { OpenAIChannelDialog } from './openai-channel-dialog'
import { AccountProxyDialog } from './openai-proxy-choice'
import { OpenAIResetDialog } from './openai-reset-dialog'
import { UsageBattery } from './usage-battery'
import {
  DETAIL_BLOCK,
  SubscriptionExpiry,
  UsageHeader,
  UsageTimestamps,
  UsageWindows,
} from './usage-details'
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
  const [resetting, setResetting] = useState<LocalAccount>()
  const [deleting, setDeleting] = useState<LocalAccount>()
  const [changingProxy, setChangingProxy] = useState<LocalAccount>()
  const proxies = useQuery({ queryKey: proxiesKey, queryFn: listProxies })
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
        <Input
          type='search'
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
      <div className='grid grid-cols-[repeat(auto-fill,minmax(min(100%,25rem),1fr))] gap-4'>
        {accounts.map((account) => {
          const proxy = proxies.data?.find((p) => p.id === account.proxy_id)
          const proxyDisabled = proxy?.enabled === false
          const nowSec = now / 1000
          const expired = account.expires_at <= nowSec
          const cooling = account.retry_after > nowSec
          const limited = account.limited_until > nowSec
          const snapshot = localAccountUsage(account.usage, now)
          const linked = Boolean(account.channels?.length)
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
                <div className='flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1'>
                  <span>
                    {t('upstreamUsage.localId')}{' '}
                    <strong className='text-foreground'>#{account.id}</strong>
                  </span>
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

                <div className={cn(DETAIL_BLOCK, 'divide-border/50 divide-y')}>
                  <SubscriptionExpiry
                    expiresAt={account.subscription_expires_at}
                    now={now}
                  />
                  <div className='flex flex-wrap items-center justify-between gap-2 py-2'>
                    <span className='text-foreground/85 inline-flex items-center gap-1.5 font-medium'>
                      <KeyRound
                        aria-hidden='true'
                        className={cn(
                          'size-3.5 shrink-0',
                          expired ? 'text-destructive' : 'opacity-75'
                        )}
                        strokeWidth={1.75}
                      />
                      {t('openaiAccount.expires')}
                    </span>
                    <span
                      className={cn(
                        'font-mono font-semibold whitespace-nowrap',
                        expired ? 'text-destructive' : 'text-foreground'
                      )}
                    >
                      {dayjs
                        .unix(account.expires_at)
                        .format('YYYY-MM-DD HH:mm')}
                    </span>
                  </div>
                </div>

                {snapshot ? (
                  <UsageWindows usage={snapshot} now={now} local showWindowId />
                ) : (
                  <p className='text-muted-foreground text-xs'>
                    {t('upstreamUsage.fetchLocalLimits', {
                      action: t('Usage'),
                    })}
                  </p>
                )}

                <ResetCardTile
                  reset={account.reset}
                  now={now}
                  busy={busy}
                  onOpen={() => setResetting(account)}
                />

                <AccountConcurrency
                  key={account.concurrency_limit ?? -1}
                  account={account}
                />

                <div className='flex flex-wrap items-center gap-1.5'>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    className='h-7 max-w-full rounded-full px-2.5 text-xs font-normal'
                    disabled={busy}
                    onClick={() => setChangingProxy(account)}
                  >
                    <Network aria-hidden='true' className='size-3.5' />
                    <span className='truncate'>
                      {t('upstreamProxy.tab')} ·{' '}
                      {proxy?.name ??
                        (account.has_proxy
                          ? t('upstreamProxy.custom')
                          : t('upstreamProxy.default'))}
                    </span>
                    {proxyDisabled && (
                      <span className='text-destructive'>{t('Disabled')}</span>
                    )}
                  </Button>
                  {account.channels?.map((ch) => (
                    <Badge
                      key={ch.id}
                      variant='secondary'
                      className='h-7 max-w-full rounded-full px-2.5 text-xs font-normal'
                    >
                      <span className='truncate' title={ch.name}>
                        #{ch.id} · {ch.name}
                      </span>
                    </Badge>
                  ))}
                  {!linked && (
                    <span className='text-muted-foreground px-1 text-xs'>
                      {t('openaiAccount.unlinked')}
                    </span>
                  )}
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
                  {account.groups.map((group) => (
                    <Badge
                      key={group}
                      variant='secondary'
                      className='max-w-full font-normal'
                    >
                      <span className='truncate'>{group}</span>
                    </Badge>
                  ))}
                  {!account.groups.length && (
                    <span className='text-muted-foreground text-xs'>
                      {t('upstreamUsage.noBinding')}
                    </span>
                  )}
                </div>
                <Button
                  size='sm'
                  variant='ghost'
                  disabled={busy}
                  onClick={() => setBinding(account)}
                >
                  {t('upstreamUsage.bindGroups')}
                </Button>
              </div>

              <footer className='bg-muted/20 flex flex-wrap items-center gap-0.5 border-t p-2 sm:gap-1 sm:px-3 max-sm:[&>button]:px-1.5'>
                <Button
                  size='sm'
                  disabled={
                    expired || busy || cooling || account.reauth_required
                  }
                  onClick={() => setCreating(account)}
                >
                  <Plus aria-hidden='true' />
                  {t('Create Channel')}
                </Button>
                <Button
                  size='sm'
                  variant='ghost'
                  disabled={
                    busy || proxyDisabled || account.reauth_required || cooling
                  }
                  onClick={() => setViewing(account)}
                >
                  {t('Usage')}
                </Button>
                <Button
                  size='sm'
                  variant='ghost'
                  disabled={busy || proxyDisabled || account.reauth_required}
                  onClick={() => refresh.mutate(account.id)}
                >
                  {t('Refresh credential')}
                </Button>
                <Button
                  size='sm'
                  variant='ghost'
                  disabled={busy}
                  onClick={() => props.onAuthorize(account)}
                >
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
                  <span className='text-muted-foreground text-xs' role='status'>
                    {t('Loading...')}
                  </span>
                )}
              </footer>
            </section>
          )
        })}
      </div>
      {binding && (
        <AccountGroupsDialog
          account={binding}
          onClose={() => setBinding(undefined)}
        />
      )}
      {resetting && (
        <OpenAIResetDialog
          account={resetting}
          now={now}
          onClose={() => {
            setResetting(undefined)
            void client.invalidateQueries({
              queryKey: openAIAccountsKey,
              exact: true,
            })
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
              void client.invalidateQueries({
                queryKey: openAIAccountsKey,
                exact: true,
              })
            }
          }}
          accountName={viewing.name}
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

function ResetCardTile(props: {
  reset: LocalAccount['reset']
  now: number
  busy: boolean
  onOpen: () => void
}) {
  const { t } = useTranslation()
  const { reset, now } = props
  const expirations = reset.snapshot?.expires_at.filter((ts) => ts * 1000 > now)
  const enabled = reset.five_hour > 0 || reset.seven_day > 0
  const hasMeta =
    enabled ||
    reset.scheduled_at > 0 ||
    reset.busy_until * 1000 > now ||
    Boolean(reset.result)

  return (
    <div className={cn(DETAIL_BLOCK, 'space-y-2 py-2.5')}>
      <div className='flex items-center justify-between gap-2'>
        <span className='text-foreground inline-flex items-center gap-1.5 font-medium'>
          <Ticket
            aria-hidden='true'
            className='text-foreground/75 size-3.5 shrink-0'
            strokeWidth={1.75}
          />
          {t('openaiReset.title')}
        </span>
        <Button
          type='button'
          size='sm'
          variant='outline'
          className='bg-background/70 h-6 px-2 text-[11px]'
          disabled={props.busy}
          onClick={props.onOpen}
        >
          {t('Manage')}
        </Button>
      </div>

      {expirations && (
        <div className='grid grid-cols-[minmax(0,1fr)_auto] items-start gap-3'>
          <div className='min-w-0 space-y-0.5'>
            <div className='text-foreground font-semibold'>
              {t('openaiReset.available', { n: expirations.length })}
            </div>
            {expirations.length > 0 && (
              <div
                className='text-muted-foreground truncate text-[11px]'
                title={
                  reset.snapshot?.fetched_at
                    ? dateLabel(reset.snapshot.fetched_at)
                    : undefined
                }
              >
                {t('openaiReset.expiry')} {dateLabel(expirations[0])}
              </div>
            )}
          </div>
          {reset.snapshot?.balance != null && (
            <div className='space-y-0.5 text-right'>
              <div className='text-muted-foreground text-[11px]'>
                {t('openaiReset.balance')}
              </div>
              <div className='text-foreground font-mono font-semibold'>
                {reset.snapshot.balance}
              </div>
            </div>
          )}
        </div>
      )}

      {hasMeta && (
        <div className='border-border/50 text-muted-foreground space-y-1 border-t pt-1.5 text-[11px]'>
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
                {dateLabel(reset.last_at)} · {t(`openaiReset.${reset.source}`)}{' '}
                · {t(`openaiReset.${reset.result}`, { windows: reset.windows })}
              </p>
            )
          )}
          {enabled && reset.auto_hold && reset.result !== 'unknown' && (
            <p>{t('openaiReset.hold')}</p>
          )}
        </div>
      )}
    </div>
  )
}

function AccountConcurrency(props: { account: LocalAccount }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const initial = props.account.concurrency_limit ?? -1
  const [value, setValue] = useState(String(initial))
  const save = useMutation({
    mutationFn: (limit: number) =>
      setAccountConcurrency(props.account.id, limit),
    onSuccess: () => client.invalidateQueries({ queryKey: openAIAccountsKey }),
  })
  return (
    <form
      className={cn(
        DETAIL_BLOCK,
        'flex flex-wrap items-center justify-between gap-2 py-2'
      )}
      title={t('openaiAccount.sharedHint')}
      onSubmit={(event) => {
        event.preventDefault()
        if (!save.isPending && value !== '' && Number.isInteger(Number(value)))
          save.mutate(Number(value))
      }}
    >
      <label className='text-foreground/85 inline-flex items-center gap-1.5 font-medium'>
        <Gauge
          aria-hidden='true'
          className='size-3.5 shrink-0 opacity-75'
          strokeWidth={1.75}
        />
        <span>{t('openaiAccount.sharedLimit')}</span>
      </label>
      <div className='flex items-center gap-1.5'>
        <Input
          type='number'
          min={-1}
          max={100000000}
          step={1}
          required
          aria-label={t('openaiAccount.sharedLimit')}
          value={value}
          disabled={save.isPending}
          onChange={(e) => setValue(e.target.value)}
          className='bg-background/70 h-7 w-20 text-right font-mono text-xs'
        />
        {value !== String(initial) && (
          <Button
            size='sm'
            variant='outline'
            type='submit'
            className='h-7 px-2 text-xs'
            disabled={save.isPending}
          >
            {t('Save')}
          </Button>
        )}
      </div>
    </form>
  )
}
