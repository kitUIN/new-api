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
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { handleServerError } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { saveUpstreamUsage } from './api'
import { usageProviderSchema } from './schema'
import type { UsageProvider, UsageProviderInput } from './types'

export function ProviderForm(props: {
  provider?: UsageProvider
  onSaved: (id: number) => void
  onClose: () => void
}) {
  const { t } = useTranslation()
  const prefix = useId()
  const client = useQueryClient()
  const form = useForm<UsageProviderInput>({
    resolver: zodResolver(usageProviderSchema),
    defaultValues: {
      name: props.provider?.name ?? '',
      base_url: props.provider?.base_url ?? '',
      access_token: '',
      refresh_token: '',
      interval_minutes: props.provider?.interval_minutes ?? 5,
    },
  })
  const save = useMutation({
    mutationFn: (value: UsageProviderInput) =>
      saveUpstreamUsage(props.provider?.id, value),
    onSuccess: (result) => {
      props.onSaved(result.id)
      void client.invalidateQueries({ queryKey: ['upstream-usage'] })
      void client.invalidateQueries({ queryKey: ['group-upstream-usage'] })
      toast.success(t('upstreamUsage.saved'))
      props.onClose()
    },
    onError: handleServerError,
  })
  const submit = form.handleSubmit((value) => {
    if (
      !props.provider ||
      value.base_url.replace(/\/+$/, '') !== props.provider.base_url
    ) {
      if (!value.access_token || !value.refresh_token) {
        form.setError('root', { message: t('upstreamUsage.tokensRequired') })
        return
      }
    }
    save.mutate(value)
  })
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) props.onClose()
      }}
    >
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-2xl'>
        <DialogHeader>
          <DialogTitle>{t('upstreamUsage.configure')}</DialogTitle>
          <DialogDescription>
            {t('upstreamUsage.credentialsHint')}
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className='space-y-4'>
          <fieldset disabled={save.isPending} className='space-y-4'>
            <div className='space-y-1'>
              <label htmlFor={`${prefix}-name`}>
                {t('upstreamUsage.providerName')}
              </label>
              <Input
                id={`${prefix}-name`}
                maxLength={128}
                {...form.register('name')}
              />
            </div>
            <div className='space-y-1'>
              <label htmlFor={`${prefix}-url`}>Base URL</label>
              <Input
                id={`${prefix}-url`}
                placeholder='https://sub2api.example.com'
                {...form.register('base_url')}
              />
            </div>
            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1'>
                <label htmlFor={`${prefix}-access`}>access_token</label>
                <Input
                  id={`${prefix}-access`}
                  type='password'
                  autoComplete='new-password'
                  {...form.register('access_token')}
                />
              </div>
              <div className='space-y-1'>
                <label htmlFor={`${prefix}-refresh`}>refresh_token</label>
                <Input
                  id={`${prefix}-refresh`}
                  type='password'
                  autoComplete='new-password'
                  {...form.register('refresh_token')}
                />
              </div>
            </div>
            <div className='space-y-1'>
              <label htmlFor={`${prefix}-interval`}>
                {t('upstreamUsage.interval')}
              </label>
              <Input
                id={`${prefix}-interval`}
                type='number'
                min={1}
                max={1440}
                {...form.register('interval_minutes', { valueAsNumber: true })}
              />
            </div>
            {Object.keys(form.formState.errors).length > 0 && (
              <p role='alert' className='text-destructive text-sm'>
                {form.formState.errors.root?.message ??
                  t('upstreamUsage.invalidForm')}
              </p>
            )}
            <div className='flex justify-end gap-2'>
              <Button type='button' variant='outline' onClick={props.onClose}>
                {t('Cancel')}
              </Button>
              <Button type='submit' disabled={save.isPending}>
                {t('Save')}
              </Button>
            </div>
          </fieldset>
        </form>
      </DialogContent>
    </Dialog>
  )
}
