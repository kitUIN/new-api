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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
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
import { Switch } from '@/components/ui/switch'
import { channelsQueryKeys } from '@/features/channels/lib/channel-actions'
import {
  configureAccountQuota,
  openAIAccountsKey,
  type LocalAccount,
} from './openai-api'
import { quotaInput, type QuotaInput } from './openai-input'

export function OpenAIQuotaDialog(props: {
  account: LocalAccount
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const id = useId()
  const form = useForm<QuotaInput>({
    resolver: zodResolver(quotaInput),
    defaultValues: {
      quota_percent: props.account.quota_percent ?? 100,
      new_session_percent: props.account.new_session_percent ?? 0,
    },
  })
  const [early, setEarly] = useState(
    (props.account.new_session_percent ?? 0) > 0
  )
  const limit = form.watch('quota_percent')
  const save = useMutation({
    mutationFn: (values: QuotaInput) =>
      configureAccountQuota(props.account.id, values),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: openAIAccountsKey })
      void client.invalidateQueries({ queryKey: channelsQueryKeys.lists() })
      void client.invalidateQueries({ queryKey: ['upstream-usage'] })
      void client.invalidateQueries({ queryKey: ['group-upstream-usage'] })
      toast.success(t('Saved successfully'))
      props.onClose()
    },
  })
  const errors = form.formState.errors
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) props.onClose()
      }}
    >
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>
            {t('openaiQuota.title')} · {props.account.name}
          </DialogTitle>
          <DialogDescription>{t('openaiQuota.description')}</DialogDescription>
        </DialogHeader>
        <form
          noValidate
          className='space-y-4'
          onSubmit={form.handleSubmit((values) => {
            if (early && !values.new_session_percent) {
              form.setError('new_session_percent', { type: 'min' })
              return
            }
            save.mutate(values)
          })}
        >
          <div className='space-y-2'>
            <label htmlFor={id} className='text-sm font-medium'>
              {t('openaiQuota.limit')}
            </label>
            <Input
              id={id}
              type='number'
              min={1}
              max={100}
              step={1}
              aria-invalid={!!errors.quota_percent}
              {...form.register('quota_percent', { valueAsNumber: true })}
            />
            {errors.quota_percent && (
              <p role='alert' className='text-destructive text-xs'>
                {t('openaiQuota.invalidLimit')}
              </p>
            )}
          </div>
          <div className='space-y-2 rounded-lg border p-3'>
            <div className='flex items-center justify-between gap-3'>
              <label htmlFor={id + '-switch'} className='text-sm font-medium'>
                {t('openaiQuota.blockNew')}
              </label>
              <Switch
                id={id + '-switch'}
                checked={early}
                disabled={!early && !(limit > 1)}
                onCheckedChange={(enabled) => {
                  setEarly(enabled)
                  form.setValue(
                    'new_session_percent',
                    enabled ? Math.min(80, limit - 1) : 0,
                    { shouldValidate: true }
                  )
                }}
              />
            </div>
            <p className='text-muted-foreground text-xs'>
              {t('openaiQuota.continue')}
            </p>
            {early && (
              <>
                <label className='block text-sm' htmlFor={id + '-new'}>
                  {t('openaiQuota.early')}
                </label>
                <Input
                  id={id + '-new'}
                  type='number'
                  min={1}
                  max={limit - 1}
                  step={1}
                  aria-invalid={!!errors.new_session_percent}
                  {...form.register('new_session_percent', {
                    valueAsNumber: true,
                  })}
                />
                {errors.new_session_percent && (
                  <p role='alert' className='text-destructive text-xs'>
                    {t('openaiQuota.invalidEarly')}
                  </p>
                )}
              </>
            )}
          </div>
          {save.isError && (
            <p role='alert' className='text-destructive text-sm'>
              {save.error.message}
            </p>
          )}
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
