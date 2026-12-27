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
import { useFormContext, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import type { ChannelFormValues } from '../../../lib'

function ServiceTierSelect(props: {
  name: 'service_tier_mode' | 'service_tier_schedule.mode'
  label: string
  description?: string
}) {
  const form = useFormContext<ChannelFormValues>()
  const { t } = useTranslation()
  const options = [
    { value: 'disabled', label: t('Do not pass through') },
    { value: 'passthrough', label: t('Pass through') },
    { value: 'fast', label: 'fast' },
    { value: 'ultrafast', label: 'ultrafast' },
  ]
  return (
    <FormField
      control={form.control}
      name={props.name}
      render={({ field }) => (
        <FormItem className='flex flex-wrap items-center justify-between gap-3'>
          <div className='min-w-32 flex-1 space-y-0.5'>
            <FormLabel className='text-sm'>{props.label}</FormLabel>
            {props.description && (
              <FormDescription>{props.description}</FormDescription>
            )}
          </div>
          <Select
            items={options}
            value={field.value ?? 'disabled'}
            onValueChange={field.onChange}
          >
            <FormControl>
              <SelectTrigger className='min-w-28 shrink-0'>
                <SelectValue />
              </SelectTrigger>
            </FormControl>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {options.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {option.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        </FormItem>
      )}
    />
  )
}

export function ChannelServiceTier() {
  const form = useFormContext<ChannelFormValues>()
  const { t } = useTranslation()
  const schedule = useWatch({
    control: form.control,
    name: 'service_tier_schedule',
  })

  return (
    <div className='space-y-3 px-4 py-3'>
      <ServiceTierSelect
        name='service_tier_mode'
        label='service_tier'
        description={t(
          'Choosing fast or ultrafast overrides the requested tier without an extra charge.'
        )}
      />
      <FormField
        control={form.control}
        name='service_tier_schedule'
        render={({ field }) => (
          <FormItem className='flex items-center justify-between gap-3'>
            <FormLabel>{t('Schedule a service_tier change')}</FormLabel>
            <FormControl>
              <Switch
                checked={!!field.value}
                onCheckedChange={(enabled) => {
                  field.onChange(
                    enabled ? { at: '', mode: 'passthrough' } : null
                  )
                }}
              />
            </FormControl>
          </FormItem>
        )}
      />
      {schedule && (
        <div className='bg-muted/40 space-y-3 rounded-lg p-3'>
          <FormField
            control={form.control}
            name='service_tier_schedule.at'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Switch time (UTC+8)')}</FormLabel>
                <FormControl>
                  <Input type='datetime-local' step={1} {...field} />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
          <ServiceTierSelect
            name='service_tier_schedule.mode'
            label={t('Switch to')}
          />
        </div>
      )}
    </div>
  )
}
