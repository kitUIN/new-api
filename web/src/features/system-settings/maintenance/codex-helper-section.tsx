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
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import {
  helperSchema,
  savedHelperSchema,
  type HelperSettings,
} from '../lib/codex-helper'
import { QuickSetupSettings } from './quick-setup-settings'

export function CodexHelperSection(props: { value: string }) {
  const { t } = useTranslation()
  let parsed: HelperSettings
  try {
    parsed = savedHelperSchema.parse(JSON.parse(props.value))
  } catch {
    return <p role='alert'>{t('Invalid ChatGPT helper settings')}</p>
  }
  return <Editor initial={parsed} />
}
function Editor(props: { initial: HelperSettings }) {
  const { t } = useTranslation()
  const update = useUpdateOption()
  const form = useForm<HelperSettings>({
    resolver: zodResolver(helperSchema),
    defaultValues: props.initial,
  })
  const { register, watch, formState } = form
  const remote = watch('remote_compaction')
  return (
    <SettingsSection title={t('ChatGPT setup assistant')}>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Enabling downloads verifies the GitHub Release templates and their Ed25519 key. Windows code signing is optional.'
        )}
      </p>
      <form
        className='max-w-3xl space-y-5 text-sm'
        onSubmit={form.handleSubmit((values) =>
          update.mutate({ key: 'CodexHelper', value: JSON.stringify(values) })
        )}
      >
        <label className='flex items-center gap-2'>
          <input type='checkbox' {...register('enabled')} />
          {t('Enable Windows downloads')}
        </label>
        <div className='grid gap-4 sm:grid-cols-2'>
          <label className='grid gap-2'>
            {t('API URL')}
            <Input
              type='url'
              placeholder='https://example.com/v1'
              required={watch('enabled')}
              {...register('url')}
            />
          </label>
          <label className='grid gap-2'>
            {t('Grant lifetime (seconds)')}
            <Input
              type='number'
              required
              min={1}
              {...register('grant_ttl_seconds', { valueAsNumber: true })}
            />
          </label>
          <label className='grid gap-2'>
            {t('Provider ID')}
            <Input required {...register('provider_id')} />
          </label>
          <label className='grid gap-2'>
            {t('Provider Name')}
            {remote ? (
              <Input value='OpenAI' readOnly />
            ) : (
              <Input required {...register('provider_name')} />
            )}
          </label>
          <label className='grid gap-2'>
            {t('Default model')}
            <Input required {...register('model')} />
          </label>
          <label className='grid gap-2'>
            {t('Reasoning Effort')}
            <select
              className='bg-background h-8 rounded-lg border px-2'
              {...register('reasoning_effort')}
            >
              {helperSchema.shape.reasoning_effort.options.map((option) => (
                <option key={option}>{option}</option>
              ))}
            </select>
          </label>
        </div>
        <p className='text-muted-foreground'>
          {t('Wire protocol')} · responses
        </p>
        <label className='flex items-center gap-2'>
          <input type='checkbox' {...register('remote_compaction')} />
          {t('Enable remote compaction (forces OpenAI as the provider name)')}
        </label>
        <label className='flex items-center gap-2'>
          <input type='checkbox' {...register('full_access')} />
          {t('Allow full access requests for existing keys only')}
        </label>
        <QuickSetupSettings form={form} />
        {Object.keys(formState.errors).length > 0 && (
          <p role='alert' className='text-destructive'>
            {t('Invalid ChatGPT helper settings')}
          </p>
        )}
        <Button type='submit' disabled={update.isPending || !formState.isDirty}>
          {update.isPending ? t('Saving...') : t('Save')}
        </Button>
      </form>
    </SettingsSection>
  )
}
