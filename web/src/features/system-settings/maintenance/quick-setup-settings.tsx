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
import type { UseFormReturn } from 'react-hook-form'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { getGroups } from '@/features/users/api'
import type { HelperSettings } from '../lib/codex-helper'

export function QuickSetupSettings(props: {
  form: UseFormReturn<HelperSettings>
}) {
  const { t } = useTranslation()
  const { register, watch, formState } = props.form
  const selected = watch('quick_setup.group')
  const groups = useQuery({
    queryKey: ['groups', 'rule-auto-groups'],
    queryFn: () => getGroups(),
    staleTime: 5 * 60 * 1000,
  })
  const choices = new Set([
    'auto',
    ...(groups.data?.data ?? []),
    ...(groups.data?.auto_groups ?? []).map((group) => group.name),
  ])
  if (selected) choices.add(selected)
  return (
    <fieldset className='min-w-0 space-y-4 rounded-xl border p-4'>
      <legend className='px-1 font-medium'>{t('One-click setup')}</legend>
      <div className='space-y-1.5'>
        <label className='flex items-center gap-2'>
          <input type='checkbox' {...register('quick_setup.enabled')} />
          {t(
            'Show one-click setup in the setup guide when Windows downloads are enabled'
          )}
        </label>
        <p className='text-muted-foreground text-xs leading-relaxed'>
          {t(
            'Downloads use an existing key if it is valid and matches the name and group. The spending limit and lifetime apply only to new keys. The user must have access to the group and default model. Full access stays off.'
          )}
        </p>
      </div>
      <div className='grid gap-4 sm:grid-cols-2'>
        <label className='grid min-w-0 content-start gap-2'>
          {t('API key name')}
          <Input required maxLength={50} {...register('quick_setup.name')} />
          {formState.errors.quick_setup?.name && (
            <span className='text-destructive text-xs'>
              {t('Use a key name of up to 50 bytes.')}
            </span>
          )}
        </label>
        <label className='grid min-w-0 content-start gap-2'>
          {t('API key group')}
          <select
            className='bg-background h-8 w-full rounded-lg border px-2'
            {...register('quick_setup.group')}
          >
            <option value=''>{t('Follow the user’s account group')}</option>
            {[...choices].sort().map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
          {(groups.isError || groups.data?.success === false) && (
            <span className='text-destructive text-xs'>
              {t('Failed to load groups')}
            </span>
          )}
        </label>
        <label className='grid gap-2'>
          {t('API key spending limit (USD)')}
          <Input
            type='number'
            step='0.000000001'
            min='0.000000001'
            max={1000000000}
            placeholder={t('Leave blank for no key limit')}
            {...register('quick_setup.quota_usd', {
              setValueAs: (value: string | number | null) =>
                value == null || value === '' ? null : Number(value),
            })}
          />
        </label>
        <label className='grid gap-2'>
          {t('API key lifetime in days (0 for no expiry)')}
          <Input
            type='number'
            min={0}
            max={36500}
            required
            {...register('quick_setup.lifetime_days', { valueAsNumber: true })}
          />
        </label>
      </div>
    </fieldset>
  )
}
