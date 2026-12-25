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
import { useId } from 'react'
import {
  FormProvider,
  useForm,
  useFormContext,
  useWatch,
} from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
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
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  initialProxyID,
  listProxies,
  openAIAccountsKey,
  proxiesKey,
  setAccountProxy,
  type LocalAccount,
} from './openai-api'
import { proxyChoice, type ProxyChoice } from './openai-input'

export function OpenAIProxyChoice(props: { account?: LocalAccount }) {
  const { t } = useTranslation()
  const id = useId()
  const form = useFormContext<ProxyChoice>()
  const value = useWatch({ control: form.control, name: 'proxy_id' }) ?? 0
  const proxies = useQuery({ queryKey: proxiesKey, queryFn: listProxies })
  const custom = initialProxyID(props.account) === -1
  return (
    <div className='min-w-0 space-y-1.5'>
      <label htmlFor={id}>{t('upstreamProxy.tab')}</label>
      <NativeSelect
        id={id}
        className='w-full'
        value={value}
        onChange={(event) => {
          form.setValue('proxy_id', Number(event.target.value), {
            shouldDirty: true,
          })
          form.resetField('proxy')
        }}
      >
        <NativeSelectOption value={0}>
          {t('upstreamProxy.default')}
        </NativeSelectOption>
        {value > 0 && !proxies.data?.some((p) => p.id === value) && (
          <NativeSelectOption value={value}>#{value}</NativeSelectOption>
        )}
        {proxies.data?.map((p) => (
          <NativeSelectOption key={p.id} value={p.id} disabled={!p.enabled}>
            {p.name} · {p.endpoint}
            {!p.enabled && ` · ${t('Disabled')}`}
          </NativeSelectOption>
        ))}
        <NativeSelectOption value={-1}>
          {t('upstreamProxy.custom')}
        </NativeSelectOption>
      </NativeSelect>
      {value === -1 && (
        <Input
          type='password'
          autoComplete='new-password'
          aria-label={t('Proxy Address')}
          placeholder={
            custom
              ? t('openaiAccount.keepProxy')
              : 'socks5://user:password@host:1080'
          }
          required={!custom}
          {...form.register('proxy')}
        />
      )}
      {proxies.isError && (
        <Button
          type='button'
          variant='outline'
          onClick={() => void proxies.refetch()}
        >
          {t('Retry')}
        </Button>
      )}
      {form.formState.errors.proxy && (
        <p role='alert' className='text-destructive text-sm'>
          {t('upstreamProxy.invalid')}
        </p>
      )}
    </div>
  )
}

export function AccountProxyDialog(props: {
  account: LocalAccount
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const form = useForm<ProxyChoice>({
    resolver: zodResolver(proxyChoice),
    defaultValues: { proxy_id: initialProxyID(props.account), proxy: '' },
  })
  const save = useMutation({
    mutationFn: () => {
      const values = form.getValues()
      return setAccountProxy(
        props.account.id,
        values.proxy_id ?? 0,
        values.proxy
      )
    },
    gcTime: 0,
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: openAIAccountsKey })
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
      <DialogContent>
        <DialogHeader>
          <DialogTitle className='break-all'>
            {t('upstreamProxy.tab')} · {props.account.name}
          </DialogTitle>
          <DialogDescription>{t('upstreamProxy.bindHint')}</DialogDescription>
        </DialogHeader>
        <FormProvider {...form}>
          <form
            className='space-y-4'
            onSubmit={form.handleSubmit((values) => {
              if (values.proxy_id === -1 && !values.proxy) {
                props.onClose()
                return
              }
              save.mutate()
            })}
          >
            <fieldset disabled={save.isPending}>
              <OpenAIProxyChoice account={props.account} />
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
        </FormProvider>
      </DialogContent>
    </Dialog>
  )
}
