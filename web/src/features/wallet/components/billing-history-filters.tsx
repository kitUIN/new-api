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
import { useEffect } from 'react'
import { z } from 'zod'
import { Controller, useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import {
  Calendar,
  Coins,
  CreditCard,
  RotateCcw,
  Search,
  User,
  X,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Collapsible, CollapsibleContent } from '@/components/ui/collapsible'
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  PAYMENT_METHOD_NAMES,
  formatTimestamp,
  getPaymentMethodName,
} from '../lib/billing'
import { getPaymentIcon } from '../lib/ui'
import type { BillingHistoryFilters } from '../types'

const emptyValues = {
  channel: '',
  user: '',
  start_time: '',
  end_time: '',
  min_money: '',
  max_money: '',
}

const schema = z
  .object({
    channel: z.string(),
    user: z.string(),
    start_time: z.string(),
    end_time: z.string(),
    min_money: z.string().regex(/^$|^\d+(\.\d{1,2})?$/),
    max_money: z.string().regex(/^$|^\d+(\.\d{1,2})?$/),
  })
  .refine(
    (data) =>
      !data.start_time || !data.end_time || data.start_time <= data.end_time,
    { path: ['end_time'] }
  )
  .refine(
    (data) =>
      !data.min_money ||
      !data.max_money ||
      Number(data.min_money) <= Number(data.max_money),
    { path: ['max_money'] }
  )

function unixSecondsToLocalInput(value?: string, adjustSeconds = 0): string {
  if (!value) return ''
  const parsed = Number(value)
  if (!Number.isFinite(parsed) || parsed <= 0) return ''
  const date = new Date(Math.max(0, parsed - adjustSeconds) * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function countActiveAdvancedFilters(
  filters: BillingHistoryFilters
): number {
  let count = 0
  if (filters.channel) count += 1
  if (filters.user) count += 1
  if (filters.start_time || filters.end_time) count += 1
  if (filters.min_money || filters.max_money) count += 1
  return count
}

interface BillingHistoryFiltersProps {
  isAdmin: boolean
  channels: string[]
  filters: BillingHistoryFilters
  open: boolean
  onOpenChange: (open: boolean) => void
  onApply: (filters: BillingHistoryFilters) => void
  onPatchFilters: (patch: Partial<BillingHistoryFilters>) => void
}

export function BillingHistoryFilterForm({
  isAdmin,
  channels: recordChannels,
  filters,
  open,
  onOpenChange,
  onApply,
  onPatchFilters,
}: BillingHistoryFiltersProps) {
  const { t } = useTranslation()
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: emptyValues,
  })

  useEffect(() => {
    form.reset({
      channel: filters.channel ?? '',
      user: filters.user ?? '',
      start_time: unixSecondsToLocalInput(filters.start_time),
      end_time: unixSecondsToLocalInput(filters.end_time, 59),
      min_money: filters.min_money ?? '',
      max_money: filters.max_money ?? '',
    })
  }, [
    filters.channel,
    filters.user,
    filters.start_time,
    filters.end_time,
    filters.min_money,
    filters.max_money,
    form,
  ])

  const applyFilters = (values: z.infer<typeof schema>) => {
    onApply({
      record_type: filters.record_type || '',
      channel: values.channel,
      user: isAdmin ? values.user.trim() : '',
      min_money: values.min_money,
      max_money: values.max_money,
      start_time: values.start_time
        ? String(Math.floor(new Date(values.start_time).getTime() / 1000))
        : '',
      end_time: values.end_time
        ? String(Math.floor(new Date(values.end_time).getTime() / 1000) + 59)
        : '',
    })
  }

  const handleResetAdvanced = () => {
    form.reset(emptyValues)
    onApply({
      record_type: filters.record_type || '',
    })
  }

  const channels = [
    { value: 'all', label: t('All') },
    ...Array.from(
      new Set([
        ...Object.keys(PAYMENT_METHOD_NAMES),
        ...recordChannels,
        filters.channel ?? '',
      ])
    )
      .filter(Boolean)
      .map((value) => ({ value, label: getPaymentMethodName(value, t) })),
  ]

  const activeChips: {
    key: string
    label: string
    onRemove: () => void
  }[] = []

  if (filters.channel) {
    activeChips.push({
      key: 'channel',
      label: `${t('walletHistory.channel')}: ${getPaymentMethodName(filters.channel, t)}`,
      onRemove: () => onPatchFilters({ channel: '' }),
    })
  }
  if (isAdmin && filters.user) {
    activeChips.push({
      key: 'user',
      label: `${t('User')}: ${filters.user}`,
      onRemove: () => onPatchFilters({ user: '' }),
    })
  }
  if (filters.start_time || filters.end_time) {
    const startText = filters.start_time
      ? formatTimestamp(Number(filters.start_time))
      : '...'
    const endText = filters.end_time
      ? formatTimestamp(Number(filters.end_time))
      : '...'
    activeChips.push({
      key: 'time',
      label: `${startText} ~ ${endText}`,
      onRemove: () => onPatchFilters({ start_time: '', end_time: '' }),
    })
  }
  if (filters.min_money || filters.max_money) {
    const rangeText =
      filters.min_money && filters.max_money
        ? `¥${filters.min_money} – ¥${filters.max_money}`
        : filters.min_money
          ? `≥ ¥${filters.min_money}`
          : `≤ ¥${filters.max_money}`
    activeChips.push({
      key: 'money',
      label: `${t('Payment')}: ${rangeText}`,
      onRemove: () => onPatchFilters({ min_money: '', max_money: '' }),
    })
  }

  return (
    <div className='space-y-2'>
      <Collapsible open={open} onOpenChange={onOpenChange}>
        <CollapsibleContent>
          <form
            className='bg-muted/30 border-border/80 flex max-h-72 flex-col gap-3 overflow-y-auto rounded-xl border p-3.5 sm:p-4'
            onSubmit={form.handleSubmit(applyFilters)}
          >
            <FieldGroup className='grid grid-cols-1 gap-3 sm:grid-cols-2 md:grid-cols-3'>
              <Controller
                name='channel'
                control={form.control}
                render={({ field }) => (
                  <Field>
                    <FieldLabel
                      htmlFor='history-channel'
                      className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'
                    >
                      <CreditCard className='size-3.5' />
                      {t('walletHistory.channel')}
                    </FieldLabel>
                    <Select
                      items={channels}
                      value={field.value || 'all'}
                      onValueChange={(value) =>
                        field.onChange(value === 'all' ? '' : (value ?? ''))
                      }
                    >
                      <SelectTrigger
                        id='history-channel'
                        className='bg-background h-9 w-full'
                      >
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent alignItemWithTrigger={false}>
                        <SelectGroup>
                          {channels.map((channel) => (
                            <SelectItem
                              key={channel.value}
                              value={channel.value}
                            >
                              <span className='flex items-center gap-2'>
                                {channel.value !== 'all' &&
                                  getPaymentIcon(
                                    channel.value,
                                    'size-3.5 shrink-0'
                                  )}
                                <span>{channel.label}</span>
                              </span>
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  </Field>
                )}
              />

              {isAdmin && (
                <Field>
                  <FieldLabel
                    htmlFor='history-user'
                    className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'
                  >
                    <User className='size-3.5' />
                    {t('walletHistory.user')}
                  </FieldLabel>
                  <Input
                    id='history-user'
                    className='bg-background h-9'
                    placeholder={t('walletHistory.user')}
                    {...form.register('user')}
                  />
                </Field>
              )}

              <Field data-invalid={!!form.formState.errors.min_money}>
                <FieldLabel
                  htmlFor='history-min_money'
                  className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'
                >
                  <Coins className='size-3.5' />
                  {t('walletHistory.min')}
                </FieldLabel>
                <Input
                  id='history-min_money'
                  type='number'
                  min='0'
                  step='0.01'
                  placeholder='0.00'
                  className='bg-background h-9 font-mono tabular-nums'
                  aria-invalid={!!form.formState.errors.min_money}
                  {...form.register('min_money')}
                />
                {form.formState.errors.min_money && (
                  <FieldError>{t('walletHistory.invalid')}</FieldError>
                )}
              </Field>

              <Field data-invalid={!!form.formState.errors.max_money}>
                <FieldLabel
                  htmlFor='history-max_money'
                  className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'
                >
                  <Coins className='size-3.5' />
                  {t('walletHistory.max')}
                </FieldLabel>
                <Input
                  id='history-max_money'
                  type='number'
                  min='0'
                  step='0.01'
                  placeholder='0.00'
                  className='bg-background h-9 font-mono tabular-nums'
                  aria-invalid={!!form.formState.errors.max_money}
                  {...form.register('max_money')}
                />
                {form.formState.errors.max_money && (
                  <FieldError>{t('walletHistory.invalid')}</FieldError>
                )}
              </Field>

              <Field data-invalid={!!form.formState.errors.start_time}>
                <FieldLabel
                  htmlFor='history-start_time'
                  className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'
                >
                  <Calendar className='size-3.5' />
                  {t('walletHistory.start')}
                </FieldLabel>
                <Input
                  id='history-start_time'
                  type='datetime-local'
                  className='bg-background h-9 text-xs'
                  aria-invalid={!!form.formState.errors.start_time}
                  {...form.register('start_time')}
                />
                {form.formState.errors.start_time && (
                  <FieldError>{t('walletHistory.invalid')}</FieldError>
                )}
              </Field>

              <Field data-invalid={!!form.formState.errors.end_time}>
                <FieldLabel
                  htmlFor='history-end_time'
                  className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'
                >
                  <Calendar className='size-3.5' />
                  {t('walletHistory.end')}
                </FieldLabel>
                <Input
                  id='history-end_time'
                  type='datetime-local'
                  className='bg-background h-9 text-xs'
                  aria-invalid={!!form.formState.errors.end_time}
                  {...form.register('end_time')}
                />
                {form.formState.errors.end_time && (
                  <FieldError>{t('walletHistory.invalid')}</FieldError>
                )}
              </Field>
            </FieldGroup>

            <div className='border-border/60 flex items-center justify-end gap-2 border-t pt-2.5'>
              <Button
                type='button'
                size='sm'
                variant='ghost'
                onClick={handleResetAdvanced}
                className='cursor-pointer gap-1.5'
              >
                <RotateCcw className='size-3.5' />
                {t('Reset')}
              </Button>
              <Button
                type='submit'
                size='sm'
                className='cursor-pointer gap-1.5'
              >
                <Search className='size-3.5' />
                {t('Search')}
              </Button>
            </div>
          </form>
        </CollapsibleContent>
      </Collapsible>

      {activeChips.length > 0 && (
        <div className='flex flex-wrap items-center gap-1.5'>
          {activeChips.map((chip) => (
            <span
              key={chip.key}
              className='bg-muted/70 text-foreground border-border/70 inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-xs'
            >
              <span className='max-w-[220px] truncate'>{chip.label}</span>
              <button
                type='button'
                onClick={chip.onRemove}
                aria-label={`${t('Clear')} ${chip.label}`}
                className='text-muted-foreground hover:text-foreground hover:bg-muted -mr-1 inline-flex size-4 cursor-pointer items-center justify-center rounded-full transition-colors'
              >
                <X className='size-3' />
              </button>
            </span>
          ))}
          {activeChips.length > 1 && (
            <button
              type='button'
              onClick={handleResetAdvanced}
              className='text-muted-foreground hover:text-foreground cursor-pointer px-1.5 text-xs underline-offset-4 transition-colors hover:underline'
            >
              {t('Clear all')}
            </button>
          )}
        </div>
      )}
    </div>
  )
}
