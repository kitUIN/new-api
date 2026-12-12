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
import { useEffect, useState } from 'react'
import * as z from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Code2, Palette } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { concurrencyLimitSchema, maxConcurrency } from '@/lib/relay-concurrency'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import { RateLimitVisualEditor } from './rate-limit-visual-editor'

const isValidJSON = (value: string | undefined) => {
  if (!value || value.trim() === '') return true
  try {
    const parsed = JSON.parse(value)
    if (typeof parsed !== 'object' || Array.isArray(parsed)) {
      return false
    }
    for (const [, val] of Object.entries(parsed)) {
      if (!Array.isArray(val) || val.length !== 2) return false
      if (typeof val[0] !== 'number' || typeof val[1] !== 'number') return false
      if (val[0] < 0 || val[1] < 1) return false
      if (val[0] > 2147483647 || val[1] > 2147483647) return false
    }
    return true
  } catch {
    return false
  }
}

function validOverrides(value: string, numericIds: boolean) {
  try {
    const parsed: unknown = JSON.parse(value.trim() || '{}')
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed))
      return false
    return Object.entries(parsed).every(([key, limit]) => {
      if (!key || key !== key.trim()) return false
      if (numericIds && !/^[1-9]\d*$/.test(key)) return false
      return Number.isInteger(limit) && limit >= 0 && limit <= maxConcurrency
    })
  } catch {
    return false
  }
}

function concurrencyFields(value: string) {
  const parsed = JSON.parse(value || '{}') as {
    group_default?: number
    user_default?: number
    channel_default?: number
    groups?: Record<string, number>
    users?: Record<string, number>
    channels?: Record<string, number>
  }
  return {
    groupDefault: parsed.group_default ?? 0,
    userDefault: parsed.user_default ?? 4,
    channelDefault: parsed.channel_default ?? 8,
    groups: JSON.stringify(parsed.groups ?? {}, null, 2),
    users: JSON.stringify(parsed.users ?? {}, null, 2),
    channels: JSON.stringify(parsed.channels ?? {}, null, 2),
  }
}

const createRateLimitSchema = (t: (key: string) => string) =>
  z.object({
    groupDefault: concurrencyLimitSchema,
    userDefault: concurrencyLimitSchema,
    channelDefault: concurrencyLimitSchema,
    groups: z.string().refine((v) => validOverrides(v, false), {
      message: t('Invalid JSON format or values out of allowed range'),
    }),
    users: z.string().refine((v) => validOverrides(v, true), {
      message: t('Invalid JSON format or values out of allowed range'),
    }),
    channels: z.string().refine((v) => validOverrides(v, true), {
      message: t('Invalid JSON format or values out of allowed range'),
    }),
    ModelRequestRateLimitEnabled: z.boolean(),
    ModelRequestRateLimitDurationMinutes: z.number().min(0),
    ModelRequestRateLimitCount: z.number().min(0).max(100000000),
    ModelRequestRateLimitSuccessCount: z.number().min(1).max(100000000),
    ModelRequestRateLimitGroup: z
      .string()
      .optional()
      .refine(isValidJSON, {
        message: t('Invalid JSON format or values out of allowed range'),
      }),
  })

type RateLimitFormValues = z.infer<ReturnType<typeof createRateLimitSchema>>

type RateLimitSectionProps = {
  defaultValues: Omit<RateLimitFormValues, ReturnTypeKeys> & {
    RelayConcurrency: string
  }
}
type ReturnTypeKeys = keyof ReturnType<typeof concurrencyFields>

function formValues(defaults: RateLimitSectionProps['defaultValues']) {
  const { RelayConcurrency, ...rate } = defaults
  return { ...rate, ...concurrencyFields(RelayConcurrency) }
}

export function RateLimitSection({ defaultValues }: RateLimitSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const [useVisualEditor, setUseVisualEditor] = useState(true)

  const rateLimitSchema = createRateLimitSchema(t)
  const limitFields = [
    { name: 'groupDefault', label: t('concurrency.groupDefault') },
    { name: 'userDefault', label: t('concurrency.userDefault') },
    { name: 'channelDefault', label: t('concurrency.channelDefault') },
  ] as const
  const overrideFields = [
    { name: 'groups', label: t('concurrency.groups') },
    { name: 'users', label: t('concurrency.users') },
    { name: 'channels', label: t('concurrency.channels') },
  ] as const

  const form = useForm<RateLimitFormValues>({
    resolver: zodResolver(rateLimitSchema),
    mode: 'onChange', // Enable real-time validation
    defaultValues: formValues(defaultValues),
  })

  useEffect(() => {
    form.reset(formValues(defaultValues))
  }, [defaultValues, form])

  const onSubmit = async (values: RateLimitFormValues) => {
    const {
      groupDefault,
      userDefault,
      channelDefault,
      groups,
      users,
      channels,
      ...rate
    } = values
    const policy = JSON.stringify({
      group_default: groupDefault,
      user_default: userDefault,
      channel_default: channelDefault,
      groups: JSON.parse(groups.trim() || '{}'),
      users: JSON.parse(users.trim() || '{}'),
      channels: JSON.parse(channels.trim() || '{}'),
    })
    const updates = Object.entries(rate).filter(
      ([key, value]) => value !== defaultValues[key as keyof typeof rate]
    )

    if (
      policy !== defaultValues.RelayConcurrency &&
      [...limitFields, ...overrideFields].some(
        ({ name }) => form.getFieldState(name).isDirty
      )
    ) {
      await updateOption.mutateAsync({ key: 'RelayConcurrency', value: policy })
    }

    for (const [key, value] of updates) {
      await updateOption.mutateAsync({ key, value: value ?? '' })
    }
  }

  return (
    <SettingsSection title={t('Rate Limiting')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save rate limits'
          />
          <FormField
            control={form.control}
            name='ModelRequestRateLimitEnabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Enable rate limiting')}</FormLabel>
                  <FormDescription>
                    {t(
                      'This controls model request rate limiting. Web/API route throttling is configured by environment variables and may still return 429.'
                    )}
                  </FormDescription>
                </SettingsSwitchContent>
                <FormControl>
                  <Switch
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                </FormControl>
              </SettingsSwitchItem>
            )}
          />

          <div className='grid gap-4 md:grid-cols-3'>
            <FormField
              control={form.control}
              name='ModelRequestRateLimitDurationMinutes'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Limit period')}</FormLabel>
                  <FormControl>
                    <div className='flex items-center gap-2'>
                      <Input
                        type='number'
                        min={0}
                        step={1}
                        {...field}
                        onChange={(e) =>
                          field.onChange(parseInt(e.target.value) || 0)
                        }
                      />
                      <span className='text-muted-foreground text-sm'>
                        {t('minutes')}
                      </span>
                    </div>
                  </FormControl>
                  <FormDescription>
                    {t('Time window for rate limiting')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='ModelRequestRateLimitCount'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Max requests per period')}</FormLabel>
                  <FormControl>
                    <div className='flex items-center gap-2'>
                      <Input
                        type='number'
                        min={0}
                        max={100000000}
                        step={1}
                        {...field}
                        onChange={(e) =>
                          field.onChange(parseInt(e.target.value) || 0)
                        }
                      />
                      <span className='text-muted-foreground text-sm'>
                        {t('times')}
                      </span>
                    </div>
                  </FormControl>
                  <FormDescription>
                    {t('Including failed requests, 0 = unlimited')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='ModelRequestRateLimitSuccessCount'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Max successful requests')}</FormLabel>
                  <FormControl>
                    <div className='flex items-center gap-2'>
                      <Input
                        type='number'
                        min={1}
                        max={100000000}
                        step={1}
                        {...field}
                        onChange={(e) =>
                          field.onChange(parseInt(e.target.value) || 1)
                        }
                      />
                      <span className='text-muted-foreground text-sm'>
                        {t('times')}
                      </span>
                    </div>
                  </FormControl>
                  <FormDescription>
                    {t('Only successful requests')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>

          <FormField
            control={form.control}
            name='ModelRequestRateLimitGroup'
            render={({ field }) => (
              <FormItem>
                <div className='flex items-center justify-between'>
                  <FormLabel>{t('Group-based rate limits')}</FormLabel>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    onClick={() => setUseVisualEditor(!useVisualEditor)}
                  >
                    {useVisualEditor ? (
                      <>
                        <Code2 className='mr-2 h-4 w-4' />
                        {t('JSON Mode')}
                      </>
                    ) : (
                      <>
                        <Palette className='mr-2 h-4 w-4' />
                        {t('Visual Mode')}
                      </>
                    )}
                  </Button>
                </div>
                <FormControl>
                  {useVisualEditor ? (
                    <RateLimitVisualEditor
                      value={field.value || ''}
                      onChange={field.onChange}
                    />
                  ) : (
                    <Textarea
                      rows={8}
                      placeholder={`{\n  "default": [200, 100],\n  "vip": [0, 1000]\n}`}
                      className='font-mono text-sm'
                      {...field}
                    />
                  )}
                </FormControl>
                {!useVisualEditor && (
                  <FormDescription>
                    <div className='space-y-1 text-xs'>
                      <p className='font-semibold'>{t('Format:')}</p>
                      <ul className='list-inside list-disc space-y-0.5 pl-2'>
                        <li>
                          {t('JSON object:')}{' '}
                          {`{"groupName": [maxRequests, maxSuccess]}`}
                        </li>
                        <li>
                          {t('Example:')}{' '}
                          {`{"default": [200, 100], "vip": [0, 1000]}`}
                        </li>
                        <li>
                          {t(
                            'maxRequests ≥ 0, maxSuccess ≥ 1, both ≤ 2,147,483,647'
                          )}
                        </li>
                        <li>
                          {t(
                            'Group config overrides global limits, shares the same period'
                          )}
                        </li>
                      </ul>
                    </div>
                  </FormDescription>
                )}
                <FormMessage />
              </FormItem>
            )}
          />
          <fieldset className='flex min-w-0 flex-col gap-4 border-t pt-5'>
            <legend className='pe-3 text-sm font-semibold'>
              {t('concurrency.title')}
            </legend>
            <p className='text-muted-foreground text-sm'>
              {t('concurrency.capacity')}
            </p>
            <div className='grid gap-4 md:grid-cols-3'>
              {limitFields.map(({ name, label }) => (
                <FormField
                  key={name}
                  control={form.control}
                  name={name}
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{label}</FormLabel>
                      <FormControl>
                        <Input
                          type='number'
                          min={0}
                          max={maxConcurrency}
                          step={1}
                          {...field}
                          onChange={(event) =>
                            field.onChange(Number(event.target.value))
                          }
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              ))}
              {overrideFields.map(({ name, label }) => (
                <FormField
                  key={name}
                  control={form.control}
                  name={name}
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{label}</FormLabel>
                      <FormControl>
                        <Textarea
                          rows={4}
                          spellCheck={false}
                          className='font-mono text-sm'
                          {...field}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Example:')}{' '}
                        {name === 'groups'
                          ? '{"default": 10, "vip": 20}'
                          : '{"42": 4, "123": 0}'}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              ))}
            </div>
          </fieldset>
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
