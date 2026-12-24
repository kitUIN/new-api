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
import { Network, Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import dayjs from '@/lib/dayjs'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { CodexUsageDialog } from '@/features/channels/components/dialogs/codex-usage-dialog'
import { AccountGroupsDialog } from './account-groups-dialog'
import { parseSubscriptionTier } from './lib'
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
import { OpenAIResetDialog, ResetStatus } from './openai-reset-dialog'
import { useUsageClock } from './use-usage-clock'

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
          const expired = account.expires_at <= now / 1000
          const cooling = account.retry_after > now / 1000
          const tier = parseSubscriptionTier(account.plan_type)
          const linked = Boolean(account.channels?.length)
          const busy =
            account.reset.busy_until > now / 1000 ||
            (refresh.isPending && refresh.variables === account.id) ||
            (usage.isFetching && viewing?.id === account.id)
          return (
            <section
              key={account.id}
              className='bg-card flex min-w-0 flex-col rounded-xl border shadow-xs'
            >
              <header className='flex items-center gap-2 border-b px-4 py-3'>
                <span className='text-muted-foreground text-xs'>
                  #{account.id}
                </span>
                <h3
                  className='min-w-0 flex-1 truncate font-semibold'
                  title={account.name}
                >
                  {account.name}
                </h3>
                {tier && <Badge variant='secondary'>{tier.label}</Badge>}
                {expired && <Badge variant='destructive'>{t('Expired')}</Badge>}
              </header>
              <div className='text-muted-foreground flex-1 space-y-1.5 px-4 py-3 text-xs break-all'>
                {account.email && account.email !== account.name && (
                  <p>{account.email}</p>
                )}
                <p className='font-mono'>{account.account_id}</p>
                <p>
                  {t('openaiAccount.expires')} ·{' '}
                  {dayjs.unix(account.expires_at).format('YYYY-MM-DD HH:mm')}
                </p>
                {account.subscription_expires_at && (
                  <p>
                    {t('upstreamUsage.subscriptionExpires')} ·{' '}
                    {account.subscription_expires_at}
                  </p>
                )}
                {account.disable_training && (
                  <p
                    className={
                      account.privacy_mode === 'training_off'
                        ? undefined
                        : 'text-destructive'
                    }
                  >
                    {account.privacy_mode === 'training_off'
                      ? t('openaiAccount.trainingOff')
                      : t('openaiAccount.trainingUnconfirmed')}
                  </p>
                )}
                {account.reauth_required && (
                  <p className='text-destructive' role='alert'>
                    {t('openaiAccount.revoked')}
                  </p>
                )}
                {cooling && !account.reauth_required && (
                  <p role='status'>
                    {t('openaiAccount.cooldown', {
                      time: dayjs.unix(account.retry_after).format('HH:mm:ss'),
                    })}
                  </p>
                )}
                {account.limited_until > now / 1000 && (
                  <p role='status'>
                    {t('openaiAccount.limitedUntil', {
                      time: dayjs
                        .unix(account.limited_until)
                        .format('YYYY-MM-DD HH:mm:ss'),
                    })}
                  </p>
                )}
                <AccountConcurrency
                  key={account.concurrency_limit ?? -1}
                  account={account}
                />
                <ResetStatus reset={account.reset} now={now} />
                <div className='flex flex-wrap items-center gap-1.5'>
                  <Button
                    size='sm'
                    variant='outline'
                    disabled={busy}
                    onClick={() => setResetting(account)}
                  >
                    {t('openaiReset.title')}
                  </Button>
                  <Button
                    size='sm'
                    variant='outline'
                    disabled={busy}
                    onClick={() => setBinding(account)}
                  >
                    {t('upstreamUsage.bindGroups')}
                  </Button>
                  {account.groups.map((group) => (
                    <Badge key={group} variant='secondary'>
                      {group}
                    </Badge>
                  ))}
                </div>
                {account.refresh_failed && (
                  <p className='text-destructive' role='alert'>
                    {t('openaiAccount.refreshFailed')}
                  </p>
                )}
                <div className='flex flex-wrap items-center gap-1.5 pt-1'>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    className='max-w-full'
                    disabled={busy}
                    onClick={() => setChangingProxy(account)}
                  >
                    <Network aria-hidden='true' />
                    <span className='truncate'>
                      {t('upstreamProxy.tab')} ·{' '}
                      {proxies.data?.find((p) => p.id === account.proxy_id)
                        ?.name ??
                        (account.has_proxy
                          ? t('upstreamProxy.custom')
                          : t('upstreamProxy.default'))}
                    </span>
                  </Button>
                  {account.channels?.map((ch) => (
                    <Badge
                      key={ch.id}
                      variant='secondary'
                      className='max-w-full'
                    >
                      <span className='truncate' title={ch.name}>
                        #{ch.id} · {ch.name}
                      </span>
                    </Badge>
                  ))}
                  {!linked && <span>{t('openaiAccount.unlinked')}</span>}
                </div>
              </div>
              <footer className='flex flex-wrap items-center gap-1 border-t p-2.5'>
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
                  disabled={busy || account.reauth_required || cooling}
                  onClick={() => setViewing(account)}
                >
                  {t('Usage')}
                </Button>
                <Button
                  size='sm'
                  variant='ghost'
                  disabled={busy || account.reauth_required}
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
      className='space-y-1 pt-1'
      onSubmit={(event) => {
        event.preventDefault()
        if (!save.isPending && value !== '' && Number.isInteger(Number(value)))
          save.mutate(Number(value))
      }}
    >
      <label className='flex flex-wrap items-center gap-2'>
        <span>{t('openaiAccount.sharedLimit')}</span>
        <Input
          type='number'
          min={-1}
          max={100000000}
          step={1}
          required
          value={value}
          disabled={save.isPending}
          onChange={(e) => setValue(e.target.value)}
          className='h-8 w-24'
        />
      </label>
      <p>{t('openaiAccount.sharedHint')}</p>
      {value !== String(initial) && (
        <Button
          size='sm'
          variant='outline'
          type='submit'
          disabled={save.isPending}
        >
          {t('Save')}
        </Button>
      )}
    </form>
  )
}
