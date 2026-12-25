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
import { useId, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Activity, Check, Globe, LoaderCircle, LockKeyhole } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  probeProxy,
  proxiesKey,
  proxyProbeKey,
  setProxyEnabled,
  type ProxyProbeKind,
  type UpstreamProxy,
} from './openai-api'

function ProbeButton(props: { proxy: UpstreamProxy; kind: ProxyProbeKind }) {
  const { t } = useTranslation()
  const statusId = useId()
  const probe = useQuery({
    queryKey: [
      ...proxyProbeKey(props.proxy.id),
      props.proxy.endpoint,
      props.kind,
    ],
    queryFn: () => probeProxy(props.proxy.id, props.kind),
    enabled: false,
    gcTime: 0,
    retry: false,
  })
  const gpt = props.kind === 'gpt'
  const Icon = gpt ? Globe : Activity
  const label = gpt ? t('upstreamProxy.gpt') : t('upstreamProxy.latency')
  const result = !probe.isFetching && probe.isSuccess ? probe.data : undefined
  function status(): string {
    if (probe.isFetching) return t('Testing...')
    if (probe.isError) return t('Failed')
    if (!result) return ''
    if (result.ok) {
      const ms = `${result.latency_ms} ms`
      return gpt ? `${t('upstreamProxy.reachable')} · ${ms}` : ms
    }
    if (result.timeout) return t('upstreamProxy.timeout')
    if (result.status_code === 407) return t('upstreamProxy.authFailed')
    if (result.status_code) return `HTTP ${result.status_code}`
    return t('Connection failed')
  }
  return (
    <div className='flex flex-col items-center gap-1'>
      <Button
        type='button'
        size='sm'
        variant='outline'
        className='h-11 cursor-pointer sm:h-7'
        title={
          gpt ? t('upstreamProxy.gptHint') : t('upstreamProxy.latencyHint')
        }
        aria-describedby={statusId}
        aria-busy={probe.isFetching}
        disabled={probe.isFetching}
        onClick={() => void probe.refetch()}
      >
        {probe.isFetching ? (
          <LoaderCircle
            className='motion-safe:animate-spin'
            aria-hidden='true'
          />
        ) : (
          <Icon aria-hidden='true' />
        )}
        {label}
      </Button>
      <span
        id={statusId}
        role='status'
        aria-label={label}
        className={cn(
          'flex items-center gap-1 text-xs tabular-nums empty:hidden',
          probe.isFetching && 'text-muted-foreground',
          result?.ok && 'text-emerald-700 dark:text-emerald-400',
          (probe.isError || result?.ok === false) && 'text-destructive'
        )}
      >
        {result?.ok && <Check className='size-3' aria-hidden='true' />}
        {status()}
      </span>
    </div>
  )
}

export function UpstreamProxyRow(props: {
  proxy: UpstreamProxy
  onEdit: (proxy: UpstreamProxy) => void
  onDelete: (proxy: UpstreamProxy) => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const switchId = useId()
  const p = props.proxy
  const [confirmDisable, setConfirmDisable] = useState(false)
  const toggle = useMutation({
    mutationFn: (enabled: boolean) => setProxyEnabled(p.id, enabled),
    onSuccess: () => setConfirmDisable(false),
    onSettled: () => client.invalidateQueries({ queryKey: proxiesKey }),
  })
  return (
    <li className='flex flex-wrap items-center gap-x-4 gap-y-3 p-4'>
      <div className='min-w-0 flex-1 basis-52 space-y-1'>
        <div className='flex items-center gap-2'>
          <span className='text-muted-foreground text-xs'>#{p.id}</span>
          <span className='truncate font-medium' title={p.name}>
            {p.name}
          </span>
          {p.authenticated && (
            <LockKeyhole
              className='size-3.5 shrink-0'
              aria-label={t('upstreamProxy.authenticated')}
            />
          )}
          <span className='text-muted-foreground shrink-0 text-xs'>
            {t('upstreamProxy.accounts', { count: p.accounts })}
          </span>
        </div>
        <p className='text-muted-foreground font-mono text-xs break-all'>
          {p.endpoint}
        </p>
      </div>
      <div className='flex items-center gap-2 text-xs'>
        <Switch
          id={switchId}
          className='cursor-pointer'
          aria-label={t('upstreamProxy.toggle', { name: p.name })}
          checked={p.enabled}
          disabled={toggle.isPending}
          onCheckedChange={(enabled) => {
            if (!enabled && p.accounts > 0) setConfirmDisable(true)
            else toggle.mutate(enabled)
          }}
        />
        <label
          htmlFor={switchId}
          className='flex min-h-11 cursor-pointer items-center sm:min-h-7'
        >
          {p.enabled ? t('Enabled') : t('Disabled')}
        </label>
      </div>
      <div className='flex flex-wrap items-start gap-2'>
        <ProbeButton proxy={p} kind='latency' />
        <ProbeButton proxy={p} kind='gpt' />
      </div>
      <div className='flex items-center gap-2'>
        <Button size='sm' variant='outline' onClick={() => props.onEdit(p)}>
          {t('Edit')}
        </Button>
        <Button
          size='sm'
          variant='ghost'
          className='text-destructive'
          disabled={p.accounts > 0}
          onClick={() => props.onDelete(p)}
        >
          {t('Delete')}
        </Button>
      </div>
      {confirmDisable && (
        <ConfirmDialog
          open
          onOpenChange={setConfirmDisable}
          title={t('Disable') + ' · ' + p.name}
          desc={t('upstreamProxy.disableHint', { count: p.accounts })}
          confirmText={t('Disable')}
          destructive
          isLoading={toggle.isPending}
          handleConfirm={() => toggle.mutate(false)}
        />
      )}
    </li>
  )
}
