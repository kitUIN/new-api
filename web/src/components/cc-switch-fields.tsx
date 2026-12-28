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
import { Controller, type UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { reasoningEfforts, type CCSwitchPreferences } from '@/lib/cc-switch'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { OptionCombobox } from '@/components/option-combobox'

type Props = {
  form: UseFormReturn<CCSwitchPreferences>
  models: { value: string; label: string }[]
}

export function CCSwitchFields(props: Props) {
  const { t } = useTranslation()
  const {
    control,
    register,
    formState: { errors },
  } = props.form
  const limits = [
    { key: 'context_window', label: t('Context window (tokens)') },
    {
      key: 'auto_compact_token_limit',
      label: t('Auto-compaction threshold (tokens)'),
    },
  ] as const
  return (
    <>
      <div className='space-y-2'>
        <Label htmlFor='cc-switch-model'>{t('Default model')}</Label>
        <Controller
          control={control}
          name='model'
          render={({ field }) => (
            <OptionCombobox
              id='cc-switch-model'
              allowCustomValue
              options={props.models}
              value={field.value}
              onValueChange={field.onChange}
              aria-invalid={!!errors.model}
              placeholder={t('Select or enter model name')}
              emptyText={t('No models found')}
            />
          )}
        />
        {errors.model && (
          <p role='alert' className='text-destructive text-xs'>
            {t('Please select a primary model')}
          </p>
        )}
      </div>
      <div className='grid grid-cols-2 items-end gap-3'>
        <div className='space-y-2'>
          <Label htmlFor='cc-effort'>{t('Reasoning effort')}</Label>
          <Controller
            control={control}
            name='reasoning_effort'
            render={({ field }) => (
              <Select
                value={field.value}
                onValueChange={(value) => {
                  if (value) field.onChange(value)
                }}
              >
                <SelectTrigger id='cc-effort' className='w-full'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent alignItemWithTrigger={false}>
                  {reasoningEfforts.map((level) => (
                    <SelectItem key={level} value={level}>
                      {level}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>
        <div className='flex min-h-8 items-center justify-between gap-2'>
          <Label htmlFor='cc-websocket'>WebSocket</Label>
          <Controller
            control={control}
            name='websocket'
            render={({ field }) => (
              <Switch
                id='cc-websocket'
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />
        </div>
      </div>
      <div className='grid gap-3 sm:grid-cols-2'>
        {limits.map(({ key, label }) => (
          <div key={key} className='flex flex-col gap-2'>
            <Label className='grow' htmlFor={'cc-' + key}>
              {label}
            </Label>
            <Input
              id={'cc-' + key}
              type='number'
              min={1}
              step={1}
              placeholder={t('Model default')}
              aria-invalid={!!errors[key]}
              {...register(key, {
                setValueAs: (value: string) =>
                  value == null || value === '' ? undefined : Number(value),
              })}
            />
          </div>
        ))}
      </div>
      {(errors.context_window || errors.auto_compact_token_limit) && (
        <p role='alert' className='text-destructive text-xs'>
          {errors.auto_compact_token_limit?.message === 'threshold'
            ? t('The threshold cannot exceed 90% of the context window.')
            : t('Enter a positive whole number.')}
        </p>
      )}
    </>
  )
}
