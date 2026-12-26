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
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { SearchInput } from '@/components/search-input'
import {
  deleteProxy,
  listProxies,
  proxiesKey,
  proxyProbeKey,
  saveProxies,
  type UpstreamProxy,
} from './openai-api'
import { proxyFormSchema, proxyLines } from './openai-input'
import { UpstreamProxyRow } from './upstream-proxy-row'

function ProxyForm(props: { proxy?: UpstreamProxy; onClose: () => void }) {
  const { t } = useTranslation()
  const id = useId()
  const client = useQueryClient()
  const form = useForm({
    resolver: zodResolver(proxyFormSchema(Boolean(props.proxy))),
    defaultValues: { name: props.proxy?.name ?? '', addresses: '' },
  })
  const save = useMutation({
    gcTime: 0,
    mutationFn: () => {
      const { name, addresses } = form.getValues()
      const items = proxyLines(addresses, name)
      if (props.proxy && !items.length)
        items.push({ name: name.trim(), url: '' })
      return saveProxies(items, props.proxy?.id)
    },
    onSuccess: () => {
      // A change of credentials may leave the public endpoint unchanged.
      if (props.proxy) {
        void client.resetQueries({ queryKey: proxyProbeKey(props.proxy.id) })
      }
      void client.invalidateQueries({ queryKey: proxiesKey })
      props.onClose()
    },
  })
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) props.onClose()
      }}
    >
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>
            {props.proxy ? t('Edit') : t('upstreamProxy.add')}
          </DialogTitle>
          <DialogDescription>
            {props.proxy
              ? t('upstreamProxy.editHint')
              : t('upstreamProxy.addHint')}
          </DialogDescription>
        </DialogHeader>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit(() => save.mutate())}
        >
          <fieldset className='space-y-4' disabled={save.isPending}>
            <div className='space-y-1'>
              <label htmlFor={id + '-name'}>{t('Name')}</label>
              <Input
                id={id + '-name'}
                maxLength={128}
                placeholder={t('upstreamProxy.nameHint')}
                {...form.register('name')}
              />
            </div>
            <div className='space-y-1'>
              <label htmlFor={id + '-url'}>{t('Proxy Address')}</label>
              {props.proxy ? (
                <Input
                  id={id + '-url'}
                  type='password'
                  autoComplete='new-password'
                  placeholder={props.proxy.endpoint}
                  {...form.register('addresses')}
                />
              ) : (
                <Textarea
                  id={id + '-url'}
                  rows={6}
                  className='font-mono text-xs'
                  autoComplete='off'
                  spellCheck={false}
                  placeholder={
                    'http://user:password@proxy.example.com:8080\nsocks5://proxy.example.com:1080'
                  }
                  {...form.register('addresses')}
                />
              )}
            </div>
            {Object.keys(form.formState.errors).length > 0 && (
              <p role='alert' className='text-destructive text-sm'>
                {t('upstreamProxy.invalid')}
              </p>
            )}
          </fieldset>
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              disabled={save.isPending}
              onClick={props.onClose}
            >
              {t('Cancel')}
            </Button>
            <Button type='submit' disabled={save.isPending}>
              {t('Save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function UpstreamProxies() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [editing, setEditing] = useState<UpstreamProxy | 'new'>()
  const [deleting, setDeleting] = useState<UpstreamProxy>()
  const [search, setSearch] = useState('')
  const query = useQuery({
    queryKey: proxiesKey,
    queryFn: listProxies,
    refetchInterval: 30000,
  })
  const remove = useMutation({
    mutationFn: deleteProxy,
    onSuccess: () => {
      setDeleting(undefined)
      void client.invalidateQueries({ queryKey: proxiesKey })
    },
    onError: () => void client.invalidateQueries({ queryKey: proxiesKey }),
  })
  const keyword = search.trim().toLowerCase()
  const proxies = query.data?.filter((p) =>
    (p.name + ' ' + p.endpoint).toLowerCase().includes(keyword)
  )
  return (
    <>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <SearchInput
          className='w-full sm:w-80'
          aria-label={t('upstreamProxy.search')}
          placeholder={t('upstreamProxy.search')}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        <Button onClick={() => setEditing('new')}>
          <Plus aria-hidden='true' />
          {t('upstreamProxy.add')}
        </Button>
      </div>
      {query.isLoading && <p role='status'>{t('Loading...')}</p>}
      {query.isError && (
        <Button variant='outline' onClick={() => void query.refetch()}>
          {t('Retry')}
        </Button>
      )}
      {proxies && !proxies.length && (
        <p
          role='status'
          className='text-muted-foreground rounded-xl border border-dashed px-4 py-12 text-center'
        >
          {keyword ? t('No results found') : t('upstreamProxy.empty')}
        </p>
      )}
      {proxies && proxies.length > 0 && (
        <ul className='divide-y rounded-xl border'>
          {proxies.map((p) => (
            <UpstreamProxyRow
              key={p.id}
              proxy={p}
              onEdit={setEditing}
              onDelete={setDeleting}
            />
          ))}
        </ul>
      )}
      {editing && (
        <ProxyForm
          proxy={editing === 'new' ? undefined : editing}
          onClose={() => setEditing(undefined)}
        />
      )}
      <ConfirmDialog
        open={Boolean(deleting)}
        onOpenChange={(open) => {
          if (!open) setDeleting(undefined)
        }}
        title={t('Delete')}
        desc={t('upstreamProxy.delete', { name: deleting?.name })}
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
