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
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import dayjs from '@/lib/dayjs'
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
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  accountUsage,
  openAIAccountsKey,
  redeemResetCredit,
  saveResetConfig,
  type LocalAccount,
} from './openai-api'
import { resetInput, type ResetInput } from './openai-input'

function dateLabel(at: number) {
  return dayjs.unix(at).format('YYYY-MM-DD HH:mm:ss')
}

export function ResetStatus(props: {
  reset: LocalAccount['reset']
  now: number
}) {
  const { t } = useTranslation()
  const reset = props.reset
  const expirations = reset.snapshot?.expires_at.filter(
    (ts) => ts * 1000 > props.now
  )
  const enabled = reset.five_hour > 0 || reset.seven_day > 0
  return (
    <>
      {reset.snapshot && expirations && (
        <p title={dateLabel(reset.snapshot.fetched_at)}>
          {t('openaiReset.title')} ·{' '}
          {t('openaiReset.available', { n: expirations.length })}
          {expirations.length > 0 &&
            ` · ${t('openaiReset.expiry')} ${dateLabel(expirations[0])}`}
          {reset.snapshot.balance != null &&
            ` · ${t('openaiReset.balance')} ${reset.snapshot.balance}`}
        </p>
      )}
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
      {reset.busy_until * 1000 > props.now ? (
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
    </>
  )
}

export function OpenAIResetDialog(props: {
  account: LocalAccount
  now: number
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const account = props.account
  const config = account.reset
  const [confirm, setConfirm] = useState<ResetInput | 'now'>()
  const form = useForm<ResetInput>({
    resolver: zodResolver(resetInput),
    defaultValues: {
      five_hour: config.five_hour,
      seven_day: config.seven_day,
      scheduled: config.scheduled_at
        ? dayjs.unix(config.scheduled_at).format('YYYY-MM-DDTHH:mm:ss')
        : '',
    },
  })
  const usage = useQuery({
    queryKey: [...openAIAccountsKey, 'usage', account.id],
    queryFn: () => accountUsage(account.id),
    enabled:
      !account.reauth_required && account.retry_after <= props.now / 1000,
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  const cards = usage.data?.data.rate_limit_reset_credits
  const balance = usage.data?.data.balance
  const action = useMutation({
    retry: false,
    mutationFn: async (input: ResetInput | 'now') => {
      if (input === 'now') return redeemResetCredit(account.id, config.version)
      await saveResetConfig(account.id, {
        version: config.version,
        five_hour: input.five_hour,
        seven_day: input.seven_day,
        scheduled_at: input.scheduled
          ? Math.floor(Date.parse(input.scheduled) / 1000)
          : 0,
      })
    },
    onSuccess: (result) => {
      if (!result) toast.success(t('openaiReset.saved'))
      else if (result.result === 'success')
        toast.success(t('openaiReset.success', { windows: result.windows }))
      else toast.warning(t(`openaiReset.${result.result}`))
    },
    onSettled: () => {
      props.onClose()
      void client.invalidateQueries({ queryKey: ['group-upstream-usage'] })
    },
  })
  const invalid = Object.keys(form.formState.errors).length > 0
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !action.isPending) props.onClose()
      }}
    >
      <DialogContent className='max-h-[90vh] overflow-y-auto'>
        <DialogHeader>
          <DialogTitle>{t('openaiReset.title')}</DialogTitle>
          <DialogDescription className='break-all'>
            #{account.id} · {account.name}
          </DialogDescription>
        </DialogHeader>
        <section className='space-y-2 rounded-lg border p-3 text-sm'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <strong>
              {usage.isFetching
                ? t('Loading...')
                : cards
                  ? t('openaiReset.available', { n: cards.available_count })
                  : t('openaiReset.query_failed')}
            </strong>
            <Button
              size='sm'
              variant='outline'
              disabled={
                action.isPending || usage.isFetching || !usage.isEnabled
              }
              onClick={() => void usage.refetch()}
            >
              {t('Refresh')}
            </Button>
          </div>
          {balance != null && (
            <p>
              {t('openaiReset.balance')} · {balance}
            </p>
          )}
          {cards && cards.expires_at.length > 0 && (
            <p className='text-muted-foreground text-xs'>
              {t('openaiReset.expiry')} ·{' '}
              {cards.expires_at.map(dateLabel).join(' / ')}
            </p>
          )}
          <Button
            type='button'
            disabled={
              action.isPending ||
              usage.isFetching ||
              usage.isError ||
              !cards?.available_count
            }
            onClick={() => setConfirm('now')}
          >
            {t('openaiReset.manual')}
          </Button>
        </section>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit((input) => {
            if (input.five_hour || input.seven_day || input.scheduled)
              setConfirm(input)
            else action.mutate(input)
          })}
        >
          <fieldset disabled={action.isPending} className='space-y-2'>
            <legend className='text-sm font-medium'>
              {t('openaiReset.auto')}
            </legend>
            <p className='text-muted-foreground text-xs'>
              {t('openaiReset.autoHint')}
            </p>
            <div className='grid grid-cols-2 gap-3'>
              {(['five_hour', 'seven_day'] as const).map((key) => (
                <label key={key} className='space-y-1 text-sm'>
                  <span>{key === 'five_hour' ? '5h' : '7d'} (%)</span>
                  <Input
                    type='number'
                    min={0}
                    max={100}
                    step={0.1}
                    required
                    {...form.register(key, { valueAsNumber: true })}
                  />
                </label>
              ))}
            </div>
            <label className='block space-y-1 pt-2 text-sm'>
              <span>{t('openaiReset.scheduled')}</span>
              <Input
                type='datetime-local'
                step={1}
                {...form.register('scheduled')}
              />
            </label>
            <p className='text-muted-foreground text-xs'>
              {t('openaiReset.scheduleHint')}
            </p>
            <Button
              type='button'
              size='sm'
              variant='outline'
              onClick={() =>
                form.setValue('scheduled', '', {
                  shouldValidate: true,
                  shouldDirty: true,
                })
              }
            >
              {t('openaiReset.clear')}
            </Button>
            {invalid && (
              <p className='text-destructive text-sm' role='alert'>
                {t('openaiReset.invalid')}
              </p>
            )}
          </fieldset>
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              disabled={action.isPending}
              onClick={props.onClose}
            >
              {t('Cancel')}
            </Button>
            <Button type='submit' disabled={action.isPending}>
              {t('Save')}
            </Button>
          </DialogFooter>
        </form>
        <ConfirmDialog
          open={!!confirm}
          onOpenChange={(open) => {
            if (!open && !action.isPending) setConfirm(undefined)
          }}
          isLoading={action.isPending}
          title={
            confirm === 'now' ? t('openaiReset.manual') : t('openaiReset.title')
          }
          desc={
            confirm === 'now' ? (
              <span>
                {t('openaiReset.confirm', { name: account.name })}{' '}
                {config.scheduled_at > 0 && t('openaiReset.keep')}
              </span>
            ) : (
              t('openaiReset.enable', { name: account.name })
            )
          }
          handleConfirm={() => {
            if (confirm) action.mutate(confirm)
          }}
        />
      </DialogContent>
    </Dialog>
  )
}
