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
import { Plus, RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import dayjs from '@/lib/dayjs'
import { handleServerError } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { SectionPageLayout } from '@/components/layout'
import { AccountGrid } from './account-grid'
import {
  deleteUpstreamUsage,
  getUpstreamUsage,
  refreshUpstreamUsage,
} from './api'
import { OpenAIAccounts } from './openai-accounts'
import {
  getLocalAccounts,
  openAIAccountsKey,
  type LocalAccount,
} from './openai-api'
import { OpenAIOAuthDialog } from './openai-oauth-dialog'
import { ProviderForm } from './provider-form'
import type { UsageProvider } from './types'
import { UpstreamProxies } from './upstream-proxies'

const proxyTab = -1

function waitingForSync(provider: UsageProvider) {
  return (
    !provider.last_sync_error &&
    (!provider.last_polled_at ||
      provider.accounts.some(
        (account) => !account.fetched_at && !account.last_error
      ))
  )
}

export function UpstreamAccounts() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [selected, setSelected] = useState<number>()
  const [authorizing, setAuthorizing] = useState<LocalAccount | 'new'>()
  const [recent, setRecent] = useState<number>()
  const local = useQuery({
    queryKey: openAIAccountsKey,
    queryFn: getLocalAccounts,
    refetchInterval: 30000,
  })
  const [editing, setEditing] = useState<UsageProvider | 'new' | null>(null)
  const [deleting, setDeleting] = useState<UsageProvider | null>(null)
  const query = useQuery({
    queryKey: ['upstream-usage'],
    queryFn: getUpstreamUsage,
    refetchInterval: (query) =>
      query.state.data?.some(waitingForSync) ? 3000 : 30_000,
  })
  const providers = query.data ?? []
  const provider =
    providers.find((item) => item.id === selected) ?? providers[0]
  const showOAuth =
    selected === 0 ||
    (selected === undefined && Boolean(local.data?.accounts.length))
  const activeTab = showOAuth ? 0 : (provider?.id ?? 0)
  const invalidate = () => {
    void client.invalidateQueries({ queryKey: ['upstream-usage'] })
    void client.invalidateQueries({ queryKey: ['group-upstream-usage'] })
  }
  const refresh = useMutation({
    mutationFn: refreshUpstreamUsage,
    onSuccess: (data) => {
      client.setQueryData(['upstream-usage'], data)
      void client.invalidateQueries({ queryKey: ['group-upstream-usage'] })
    },
    onError: (error) => {
      handleServerError(error)
      invalidate()
    },
  })
  const remove = useMutation({
    mutationFn: deleteUpstreamUsage,
    onSuccess: () => {
      setDeleting(null)
      invalidate()
    },
    onError: handleServerError,
  })
  const syncing =
    provider &&
    (waitingForSync(provider) ||
      (refresh.isPending && refresh.variables === provider.id))
  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('upstreamUsage.title')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <Button onClick={() => setAuthorizing('new')}>
            <Plus aria-hidden='true' />
            {t('openaiAccount.add')}
          </Button>
          <Button variant='outline' onClick={() => setEditing('new')}>
            <Plus aria-hidden='true' />
            {t('upstreamUsage.addProvider')}
          </Button>
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          {query.isError && (
            <div role='alert' className='mb-3 flex items-center gap-3 text-sm'>
              {t('upstreamUsage.loadFailed')}
              <Button variant='outline' onClick={() => void query.refetch()}>
                {t('Retry')}
              </Button>
            </div>
          )}
          <Tabs
            className='min-w-0 gap-4'
            value={selected === proxyTab ? proxyTab : activeTab}
            onValueChange={(value) => setSelected(Number(value))}
          >
            <div className='overflow-x-auto'>
              <TabsList
                aria-label={t('upstreamUsage.title')}
                className='group-data-horizontal/tabs:h-10'
              >
                <TabsTrigger className='flex-none px-3' value={0}>
                  OpenAI OAuth
                  <span className='text-muted-foreground text-xs tabular-nums'>
                    {local.data?.accounts.length}
                  </span>
                </TabsTrigger>
                <TabsTrigger className='flex-none px-3' value={proxyTab}>
                  {t('upstreamProxy.tab')}
                </TabsTrigger>
                {providers.map((item) => (
                  <TabsTrigger
                    className='flex-none px-3'
                    key={item.id}
                    value={item.id}
                    title={item.base_url}
                  >
                    <span className='max-w-52 truncate'>
                      {item.name || item.base_url}
                    </span>
                    <span className='text-muted-foreground text-xs tabular-nums'>
                      {item.accounts.length}
                    </span>
                    {item.last_sync_error && (
                      <span
                        className='text-destructive'
                        aria-label={t('upstreamUsage.syncFailed')}
                      >
                        !
                      </span>
                    )}
                  </TabsTrigger>
                ))}
              </TabsList>
            </div>
            <TabsContent value={0} className='min-w-0 space-y-4'>
              {local.isLoading && <p role='status'>{t('Loading...')}</p>}
              {local.isError && (
                <Button variant='outline' onClick={() => void local.refetch()}>
                  {t('upstreamUsage.loadFailed')} · {t('Retry')}
                </Button>
              )}
              {local.data && (
                <OpenAIAccounts
                  key={recent}
                  recent={recent}
                  accounts={local.data.accounts}
                  models={local.data.codex_models}
                  onAuthorize={(account) => setAuthorizing(account ?? 'new')}
                />
              )}
            </TabsContent>
            <TabsContent value={proxyTab} className='min-w-0 space-y-4'>
              <UpstreamProxies />
            </TabsContent>
            {provider && (
              <TabsContent
                value={provider.id}
                key={provider.id}
                className='min-w-0 space-y-4'
              >
                <header className='flex flex-wrap items-center justify-between gap-3'>
                  <div className='min-w-0 space-y-1'>
                    <h3
                      className='truncate font-medium'
                      title={provider.base_url}
                    >
                      {provider.base_url}
                    </h3>
                    <p className='text-muted-foreground flex flex-wrap gap-x-3 text-xs'>
                      <span>
                        {t('upstreamUsage.everyMinutes', {
                          minutes: provider.interval_minutes,
                        })}
                      </span>
                      {provider.last_polled_at > 0 && (
                        <span>
                          {t('upstreamUsage.lastSync')}:{' '}
                          {dayjs
                            .unix(provider.last_polled_at)
                            .format('MM-DD HH:mm:ss')}
                        </span>
                      )}
                    </p>
                  </div>
                  <div className='flex flex-wrap gap-2'>
                    <Button
                      variant='outline'
                      disabled={refresh.isPending}
                      onClick={() => refresh.mutate(provider.id)}
                    >
                      <RefreshCw
                        aria-hidden='true'
                        className={syncing ? 'motion-safe:animate-spin' : ''}
                      />
                      {syncing
                        ? t('upstreamUsage.syncing')
                        : t('upstreamUsage.refresh')}
                    </Button>
                    <Button
                      variant='outline'
                      onClick={() => setEditing(provider)}
                    >
                      {t('Edit')}
                    </Button>
                    <Button
                      variant='outline'
                      className='text-destructive'
                      onClick={() => setDeleting(provider)}
                    >
                      {t('Delete')}
                    </Button>
                  </div>
                </header>
                {provider.last_sync_error && (
                  <p
                    role='alert'
                    className='bg-destructive/10 text-destructive rounded-lg p-3 text-sm'
                  >
                    {t('upstreamUsage.syncFailed')} · {provider.last_sync_error}
                  </p>
                )}
                {provider.accounts.length > 0 && (
                  <AccountGrid provider={provider} />
                )}
                {!provider.accounts.length && !provider.last_sync_error && (
                  <p
                    role='status'
                    className='text-muted-foreground rounded-xl border py-12 text-center'
                  >
                    {syncing
                      ? t('upstreamUsage.syncing')
                      : t('upstreamUsage.noAccounts')}
                  </p>
                )}
              </TabsContent>
            )}
          </Tabs>
        </SectionPageLayout.Content>
      </SectionPageLayout>
      {authorizing && (
        <OpenAIOAuthDialog
          account={authorizing === 'new' ? undefined : authorizing}
          onClose={() => setAuthorizing(undefined)}
          onSaved={(id) => {
            setSelected(0)
            setRecent(id)
            setAuthorizing(undefined)
          }}
        />
      )}
      {editing !== null && (
        <ProviderForm
          provider={editing === 'new' ? undefined : editing}
          onSaved={setSelected}
          onClose={() => setEditing(null)}
        />
      )}
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => {
          if (!open) setDeleting(null)
        }}
        title={t('upstreamUsage.deleteTitle')}
        desc={t('upstreamUsage.deleteDescription', { url: deleting?.base_url })}
        destructive
        confirmText={t('Delete')}
        isLoading={remove.isPending}
        handleConfirm={() => {
          if (deleting) remove.mutate(deleting.id)
        }}
      />
    </>
  )
}
