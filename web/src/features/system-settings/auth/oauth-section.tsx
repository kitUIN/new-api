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
import { useRef, useState } from 'react'
import * as z from 'zod'
import axios from 'axios'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { FormDirtyIndicator } from '../components/form-dirty-indicator'
import { FormNavigationGuard } from '../components/form-navigation-guard'
import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

const oauthSchema = z.object({
  GitHubOAuthEnabled: z.boolean(),
  GitHubClientId: z.string(),
  GitHubClientSecret: z.string(),
  discord: z.object({
    enabled: z.boolean(),
    client_id: z.string(),
    client_secret: z.string(),
  }),
  oidc: z.object({
    enabled: z.boolean(),
    client_id: z.string(),
    client_secret: z.string(),
    well_known: z.string(),
    authorization_endpoint: z.string(),
    token_endpoint: z.string(),
    user_info_endpoint: z.string(),
  }),
  TelegramOAuthEnabled: z.boolean(),
  TelegramBotToken: z.string(),
  TelegramBotName: z.string(),
  LinuxDOOAuthEnabled: z.boolean(),
  LinuxDOClientId: z.string(),
  LinuxDOClientSecret: z.string(),
  LinuxDOMinimumTrustLevel: z.string(),
  WeChatAuthEnabled: z.boolean(),
  WeChatServerAddress: z.string(),
  WeChatServerToken: z.string(),
  WeChatAccountQRCodeImageURL: z.string(),
  QQAuthEnabled: z.boolean(),
  QQCallbackAddress: z.string(),
  QQCallbackAccessToken: z.string(),
  QQNumber: z.string(),
  QQAdminNumber: z.string(),
  QQNotificationGroup: z.string(),
  QQFriendLink: z.string(),
  qq_group_change_notify_setting: z.object({
    group_ratio_change_enabled: z.boolean(),
    group_ratio_change_target: z.string(),
    binding_change_enabled: z.boolean(),
    binding_change_target: z.string(),
    user_usable_group_change_enabled: z.boolean(),
    user_usable_group_change_target: z.string(),
    fingerprint_mismatch_enabled: z.boolean(),
    fingerprint_mismatch_target: z.string(),
    degradation_mismatch_enabled: z.boolean(),
    degradation_mismatch_target: z.string(),
  }),
})

const oauthTabContentClassName =
  'grid min-w-0 gap-x-5 gap-y-6 lg:grid-cols-2 [&>[data-slot=form-item]]:min-w-0 lg:[&>[data-slot=form-item]:has([data-slot=switch])]:col-span-2'

const deferredEnableOptionKeys = new Set([
  'GitHubOAuthEnabled',
  'discord.enabled',
  'oidc.enabled',
  'TelegramOAuthEnabled',
  'LinuxDOOAuthEnabled',
  'WeChatAuthEnabled',
  'QQAuthEnabled',
])

type OAuthFormValues = z.infer<typeof oauthSchema>

type OAuthDefaultValues = {
  GitHubOAuthEnabled: boolean
  GitHubClientId?: string
  GitHubClientSecret?: string
  'discord.enabled': boolean
  'discord.client_id'?: string
  'discord.client_secret'?: string
  'oidc.enabled': boolean
  'oidc.client_id'?: string
  'oidc.client_secret'?: string
  'oidc.well_known'?: string
  'oidc.authorization_endpoint'?: string
  'oidc.token_endpoint'?: string
  'oidc.user_info_endpoint'?: string
  TelegramOAuthEnabled: boolean
  TelegramBotToken?: string
  TelegramBotName?: string
  LinuxDOOAuthEnabled: boolean
  LinuxDOClientId?: string
  LinuxDOClientSecret?: string
  LinuxDOMinimumTrustLevel?: string
  WeChatAuthEnabled: boolean
  WeChatServerAddress?: string
  WeChatServerToken?: string
  WeChatAccountQRCodeImageURL?: string
  QQAuthEnabled: boolean
  QQCallbackAddress?: string
  QQCallbackAccessToken?: string
  QQNumber?: string
  QQAdminNumber?: string
  QQNotificationGroup?: string
  QQFriendLink?: string
  'qq_group_change_notify_setting.group_ratio_change_enabled': boolean
  'qq_group_change_notify_setting.group_ratio_change_target': string
  'qq_group_change_notify_setting.binding_change_enabled': boolean
  'qq_group_change_notify_setting.binding_change_target': string
  'qq_group_change_notify_setting.user_usable_group_change_enabled': boolean
  'qq_group_change_notify_setting.user_usable_group_change_target': string
  'qq_group_change_notify_setting.fingerprint_mismatch_enabled': boolean
  'qq_group_change_notify_setting.fingerprint_mismatch_target': string
  'qq_group_change_notify_setting.degradation_mismatch_enabled': boolean
  'qq_group_change_notify_setting.degradation_mismatch_target': string
}

type OAuthSectionProps = {
  defaultValues: OAuthDefaultValues
}

const qqNotifyTargetOptions = [
  { value: 'admin', labelKey: 'Admin' },
  { value: 'group', labelKey: 'Notification Group' },
  { value: 'both', labelKey: 'Both' },
] as const

type QQNotifyTargetFieldProps = {
  value: string
  onChange: (value: string) => void
  disabled?: boolean
}

function normalizeQQNotifyTarget(target: string | undefined) {
  if (target === 'admin' || target === 'both') return target
  return 'group'
}

function QQNotifyTargetField({
  value,
  onChange,
  disabled,
}: QQNotifyTargetFieldProps) {
  const { t } = useTranslation()

  return (
    <ToggleGroup
      value={[normalizeQQNotifyTarget(value)]}
      variant='outline'
      size='sm'
      onValueChange={(nextValue) => {
        const [selectedValue] = nextValue
        if (selectedValue) onChange(selectedValue)
      }}
      disabled={disabled}
      className='flex flex-wrap justify-end gap-2'
    >
      {qqNotifyTargetOptions.map((option) => (
        <ToggleGroupItem key={option.value} value={option.value}>
          {t(option.labelKey)}
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  )
}

function toOAuthFormValues(values: OAuthDefaultValues): OAuthFormValues {
  return {
    GitHubOAuthEnabled: values.GitHubOAuthEnabled,
    GitHubClientId: values.GitHubClientId ?? '',
    GitHubClientSecret: values.GitHubClientSecret ?? '',
    discord: {
      enabled: values['discord.enabled'],
      client_id: values['discord.client_id'] ?? '',
      client_secret: values['discord.client_secret'] ?? '',
    },
    oidc: {
      enabled: values['oidc.enabled'],
      client_id: values['oidc.client_id'] ?? '',
      client_secret: values['oidc.client_secret'] ?? '',
      well_known: values['oidc.well_known'] ?? '',
      authorization_endpoint: values['oidc.authorization_endpoint'] ?? '',
      token_endpoint: values['oidc.token_endpoint'] ?? '',
      user_info_endpoint: values['oidc.user_info_endpoint'] ?? '',
    },
    TelegramOAuthEnabled: values.TelegramOAuthEnabled,
    TelegramBotToken: values.TelegramBotToken ?? '',
    TelegramBotName: values.TelegramBotName ?? '',
    LinuxDOOAuthEnabled: values.LinuxDOOAuthEnabled,
    LinuxDOClientId: values.LinuxDOClientId ?? '',
    LinuxDOClientSecret: values.LinuxDOClientSecret ?? '',
    LinuxDOMinimumTrustLevel: values.LinuxDOMinimumTrustLevel ?? '',
    WeChatAuthEnabled: values.WeChatAuthEnabled,
    WeChatServerAddress: values.WeChatServerAddress ?? '',
    WeChatServerToken: values.WeChatServerToken ?? '',
    WeChatAccountQRCodeImageURL: values.WeChatAccountQRCodeImageURL ?? '',
    QQAuthEnabled: values.QQAuthEnabled,
    QQCallbackAddress: values.QQCallbackAddress ?? '',
    QQCallbackAccessToken: values.QQCallbackAccessToken ?? '',
    QQNumber: values.QQNumber ?? '',
    QQAdminNumber: values.QQAdminNumber ?? '',
    QQNotificationGroup: values.QQNotificationGroup ?? '',
    QQFriendLink: values.QQFriendLink ?? '',
    qq_group_change_notify_setting: {
      group_ratio_change_enabled:
        values['qq_group_change_notify_setting.group_ratio_change_enabled'],
      group_ratio_change_target: normalizeQQNotifyTarget(
        values['qq_group_change_notify_setting.group_ratio_change_target']
      ),
      binding_change_enabled:
        values['qq_group_change_notify_setting.binding_change_enabled'],
      binding_change_target: normalizeQQNotifyTarget(
        values['qq_group_change_notify_setting.binding_change_target']
      ),
      user_usable_group_change_enabled:
        values[
          'qq_group_change_notify_setting.user_usable_group_change_enabled'
        ],
      user_usable_group_change_target: normalizeQQNotifyTarget(
        values['qq_group_change_notify_setting.user_usable_group_change_target']
      ),
      fingerprint_mismatch_enabled:
        values['qq_group_change_notify_setting.fingerprint_mismatch_enabled'],
      fingerprint_mismatch_target: normalizeQQNotifyTarget(
        values['qq_group_change_notify_setting.fingerprint_mismatch_target']
      ),
      degradation_mismatch_enabled:
        values['qq_group_change_notify_setting.degradation_mismatch_enabled'],
      degradation_mismatch_target: normalizeQQNotifyTarget(
        values['qq_group_change_notify_setting.degradation_mismatch_target']
      ),
    },
  }
}

function toFlatOAuthOptions(values: OAuthFormValues): OAuthDefaultValues {
  return {
    GitHubOAuthEnabled: values.GitHubOAuthEnabled,
    GitHubClientId: values.GitHubClientId,
    GitHubClientSecret: values.GitHubClientSecret,
    'discord.enabled': values.discord.enabled,
    'discord.client_id': values.discord.client_id,
    'discord.client_secret': values.discord.client_secret,
    'oidc.enabled': values.oidc.enabled,
    'oidc.client_id': values.oidc.client_id,
    'oidc.client_secret': values.oidc.client_secret,
    'oidc.well_known': values.oidc.well_known,
    'oidc.authorization_endpoint': values.oidc.authorization_endpoint,
    'oidc.token_endpoint': values.oidc.token_endpoint,
    'oidc.user_info_endpoint': values.oidc.user_info_endpoint,
    TelegramOAuthEnabled: values.TelegramOAuthEnabled,
    TelegramBotToken: values.TelegramBotToken,
    TelegramBotName: values.TelegramBotName,
    LinuxDOOAuthEnabled: values.LinuxDOOAuthEnabled,
    LinuxDOClientId: values.LinuxDOClientId,
    LinuxDOClientSecret: values.LinuxDOClientSecret,
    LinuxDOMinimumTrustLevel: values.LinuxDOMinimumTrustLevel,
    WeChatAuthEnabled: values.WeChatAuthEnabled,
    WeChatServerAddress: values.WeChatServerAddress,
    WeChatServerToken: values.WeChatServerToken,
    WeChatAccountQRCodeImageURL: values.WeChatAccountQRCodeImageURL,
    QQAuthEnabled: values.QQAuthEnabled,
    QQCallbackAddress: values.QQCallbackAddress,
    QQCallbackAccessToken: values.QQCallbackAccessToken,
    QQNumber: values.QQNumber,
    QQAdminNumber: values.QQAdminNumber,
    QQNotificationGroup: values.QQNotificationGroup,
    QQFriendLink: values.QQFriendLink,
    'qq_group_change_notify_setting.group_ratio_change_enabled':
      values.qq_group_change_notify_setting.group_ratio_change_enabled,
    'qq_group_change_notify_setting.group_ratio_change_target':
      normalizeQQNotifyTarget(
        values.qq_group_change_notify_setting.group_ratio_change_target
      ),
    'qq_group_change_notify_setting.binding_change_enabled':
      values.qq_group_change_notify_setting.binding_change_enabled,
    'qq_group_change_notify_setting.binding_change_target':
      normalizeQQNotifyTarget(
        values.qq_group_change_notify_setting.binding_change_target
      ),
    'qq_group_change_notify_setting.user_usable_group_change_enabled':
      values.qq_group_change_notify_setting.user_usable_group_change_enabled,
    'qq_group_change_notify_setting.user_usable_group_change_target':
      normalizeQQNotifyTarget(
        values.qq_group_change_notify_setting.user_usable_group_change_target
      ),
    'qq_group_change_notify_setting.fingerprint_mismatch_enabled':
      values.qq_group_change_notify_setting.fingerprint_mismatch_enabled,
    'qq_group_change_notify_setting.fingerprint_mismatch_target':
      normalizeQQNotifyTarget(
        values.qq_group_change_notify_setting.fingerprint_mismatch_target
      ),
    'qq_group_change_notify_setting.degradation_mismatch_enabled':
      values.qq_group_change_notify_setting.degradation_mismatch_enabled,
    'qq_group_change_notify_setting.degradation_mismatch_target':
      normalizeQQNotifyTarget(
        values.qq_group_change_notify_setting.degradation_mismatch_target
      ),
  }
}

export function OAuthSection({ defaultValues }: OAuthSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const [activeTab, setActiveTab] = useState('github')

  // Normalize flat option keys into nested form values (only at mount) so
  // React Hook Form's defaultValues match the nested paths created by dotted
  // field names (discord.*, oidc.*, qq_group_change_notify_setting.*).
  const initialDefaults = toOAuthFormValues(defaultValues)
  const savedBaselineRef = useRef<OAuthFormValues>(initialDefaults)

  const form = useForm<OAuthFormValues>({
    resolver: zodResolver(oauthSchema),
    defaultValues: initialDefaults,
  })

  const onSubmit = async (submittedData: OAuthFormValues) => {
    const nextValues: OAuthFormValues = {
      ...submittedData,
      discord: { ...submittedData.discord },
      oidc: { ...submittedData.oidc },
      qq_group_change_notify_setting: {
        ...submittedData.qq_group_change_notify_setting,
      },
    }

    if (nextValues.oidc.well_known && nextValues.oidc.well_known !== '') {
      if (
        !nextValues.oidc.well_known.startsWith('http://') &&
        !nextValues.oidc.well_known.startsWith('https://')
      ) {
        toast.error(t('Well-Known URL must start with http:// or https://'))
        return
      }

      try {
        const res = await axios.create().get(nextValues.oidc.well_known)
        const authEndpoint = res.data['authorization_endpoint'] || ''
        const tokenEndpoint = res.data['token_endpoint'] || ''
        const userInfoEndpoint = res.data['userinfo_endpoint'] || ''

        nextValues.oidc.authorization_endpoint = authEndpoint
        nextValues.oidc.token_endpoint = tokenEndpoint
        nextValues.oidc.user_info_endpoint = userInfoEndpoint

        form.setValue('oidc.authorization_endpoint', authEndpoint)
        form.setValue('oidc.token_endpoint', tokenEndpoint)
        form.setValue('oidc.user_info_endpoint', userInfoEndpoint)

        toast.success(t('OIDC configuration fetched successfully'))
      } catch (err) {
        // eslint-disable-next-line no-console
        console.error(err)
        toast.error(
          t(
            'Failed to fetch OIDC configuration. Please check the URL and network status'
          )
        )
        return
      }
    }

    const baselineFlat = toFlatOAuthOptions(savedBaselineRef.current)
    const nextFlat = toFlatOAuthOptions(nextValues)

    // Find changed fields by comparing to last saved values
    const updates = Object.entries(nextFlat).filter(
      ([key, value]) => value !== baselineFlat[key as keyof OAuthDefaultValues]
    )

    if (updates.length === 0) {
      toast.info(t('No changes to save'))
      form.reset(savedBaselineRef.current)
      return
    }

    const orderedUpdates = [...updates].sort(([leftKey], [rightKey]) => {
      const leftDeferred = deferredEnableOptionKeys.has(leftKey)
      const rightDeferred = deferredEnableOptionKeys.has(rightKey)
      if (leftDeferred === rightDeferred) return 0
      return leftDeferred ? 1 : -1
    })

    // Save all changed fields. Enable toggles are submitted last because the
    // backend validates provider credentials before allowing them to be enabled.
    const updatedBaselineFlat: Record<string, string | boolean | undefined> = {
      ...baselineFlat,
    }
    let hasFailure = false

    try {
      for (const [key, value] of orderedUpdates) {
        const result = await updateOption.mutateAsync({
          key,
          value: value ?? '',
        })
        if (result.success) {
          updatedBaselineFlat[key] = value ?? ''
        } else {
          hasFailure = true
        }
      }
    } catch {
      hasFailure = true
    }

    const nextBaseline = toOAuthFormValues(
      updatedBaselineFlat as OAuthDefaultValues
    )
    savedBaselineRef.current = nextBaseline

    if (hasFailure) {
      form.reset(nextBaseline, {
        keepValues: true,
        keepDirty: true,
      })
      return
    }

    // Reset form dirty state after successful save
    form.reset(nextBaseline)
  }

  const handleReset = () => {
    form.reset(savedBaselineRef.current, {
      keepDirty: false,
      keepDirtyValues: false,
      keepErrors: false,
    })
    toast.success(t('Form reset to saved values'))
  }

  return (
    <>
      <FormNavigationGuard when={form.formState.isDirty} />

      <SettingsSection title={t('OAuth Integrations')}>
        <Form {...form}>
          <SettingsForm
            onSubmit={(event) => form.handleSubmit(onSubmit)(event)}
          >
            <SettingsPageFormActions
              onSave={() => form.handleSubmit(onSubmit)()}
              onReset={handleReset}
              isSaving={updateOption.isPending}
              isResetDisabled={!form.formState.isDirty}
            />
            <FormDirtyIndicator isDirty={form.formState.isDirty} />

            <Tabs value={activeTab} onValueChange={setActiveTab}>
              <TabsList className='grid w-full grid-cols-2 sm:grid-cols-3 lg:grid-cols-7'>
                <TabsTrigger value='github'>{t('GitHub')}</TabsTrigger>
                <TabsTrigger value='discord'>{t('Discord')}</TabsTrigger>
                <TabsTrigger value='oidc'>{t('OIDC')}</TabsTrigger>
                <TabsTrigger value='telegram'>{t('Telegram')}</TabsTrigger>
                <TabsTrigger value='linuxdo'>{t('LinuxDO')}</TabsTrigger>
                <TabsTrigger value='wechat'>{t('WeChat')}</TabsTrigger>
                <TabsTrigger value='qq'>{t('QQ')}</TabsTrigger>
              </TabsList>

              <TabsContent value='github' className={oauthTabContentClassName}>
                <FormField
                  control={form.control}
                  name='GitHubOAuthEnabled'
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{t('Enable GitHub OAuth')}</FormLabel>
                        <FormDescription>
                          {t('Allow users to sign in with GitHub')}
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

                <FormField
                  control={form.control}
                  name='GitHubClientId'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Client ID')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('Your GitHub OAuth Client ID')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='GitHubClientSecret'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Client Secret')}</FormLabel>
                      <FormControl>
                        <Input
                          type='password'
                          placeholder={t('Your GitHub OAuth Client Secret')}
                          autoComplete='new-password'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </TabsContent>

              <TabsContent value='discord' className={oauthTabContentClassName}>
                <FormField
                  control={form.control}
                  name='discord.enabled'
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{t('Enable Discord OAuth')}</FormLabel>
                        <FormDescription>
                          {t('Allow users to sign in with Discord')}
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

                <FormField
                  control={form.control}
                  name='discord.client_id'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Client ID')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('Your Discord OAuth Client ID')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='discord.client_secret'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Client Secret')}</FormLabel>
                      <FormControl>
                        <Input
                          type='password'
                          placeholder={t('Your Discord OAuth Client Secret')}
                          autoComplete='new-password'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </TabsContent>

              <TabsContent value='oidc' className={oauthTabContentClassName}>
                <FormField
                  control={form.control}
                  name='oidc.enabled'
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{t('Enable OIDC')}</FormLabel>
                        <FormDescription>
                          {t('Allow users to sign in with OpenID Connect')}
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

                <FormField
                  control={form.control}
                  name='oidc.client_id'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Client ID')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('OIDC Client ID')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='oidc.client_secret'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Client Secret')}</FormLabel>
                      <FormControl>
                        <Input
                          type='password'
                          placeholder={t('OIDC Client Secret')}
                          autoComplete='new-password'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='oidc.well_known'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Well-Known URL')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t(
                            'https://provider.com/.well-known/openid-configuration'
                          )}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Auto-discovers endpoints from the provider')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='oidc.authorization_endpoint'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>
                        {t('Authorization Endpoint (Optional)')}
                      </FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('Override auto-discovered endpoint')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='oidc.token_endpoint'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Token Endpoint (Optional)')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('Override auto-discovered endpoint')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='oidc.user_info_endpoint'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>
                        {t('User Info Endpoint (Optional)')}
                      </FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('Override auto-discovered endpoint')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </TabsContent>

              <TabsContent
                value='telegram'
                className={oauthTabContentClassName}
              >
                <FormField
                  control={form.control}
                  name='TelegramOAuthEnabled'
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{t('Enable Telegram OAuth')}</FormLabel>
                        <FormDescription>
                          {t('Allow users to sign in with Telegram')}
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

                <FormField
                  control={form.control}
                  name='TelegramBotToken'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Bot Token')}</FormLabel>
                      <FormControl>
                        <Input
                          type='password'
                          placeholder={t('Your Telegram Bot Token')}
                          autoComplete='new-password'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='TelegramBotName'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Bot Name')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('Your Bot Name')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </TabsContent>

              <TabsContent value='linuxdo' className={oauthTabContentClassName}>
                <FormField
                  control={form.control}
                  name='LinuxDOOAuthEnabled'
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{t('Enable LinuxDO OAuth')}</FormLabel>
                        <FormDescription>
                          {t('Allow users to sign in with LinuxDO')}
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

                <FormField
                  control={form.control}
                  name='LinuxDOClientId'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Client ID')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('LinuxDO Client ID')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='LinuxDOClientSecret'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Client Secret')}</FormLabel>
                      <FormControl>
                        <Input
                          type='password'
                          placeholder={t('LinuxDO Client Secret')}
                          autoComplete='new-password'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='LinuxDOMinimumTrustLevel'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Minimum Trust Level')}</FormLabel>
                      <FormControl>
                        <Input placeholder='0' autoComplete='off' {...field} />
                      </FormControl>
                      <FormDescription>
                        {t('Minimum LinuxDO trust level required')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </TabsContent>

              <TabsContent value='wechat' className={oauthTabContentClassName}>
                <FormField
                  control={form.control}
                  name='WeChatAuthEnabled'
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{t('Enable WeChat Auth')}</FormLabel>
                        <FormDescription>
                          {t('Allow users to sign in with WeChat')}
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

                <FormField
                  control={form.control}
                  name='WeChatServerAddress'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Server Address')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('https://wechat-server.example.com')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='WeChatServerToken'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Server Token')}</FormLabel>
                      <FormControl>
                        <Input
                          type='password'
                          placeholder={t('Server Token')}
                          autoComplete='new-password'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='WeChatAccountQRCodeImageURL'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('QR Code Image URL')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('https://example.com/qr-code.png')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </TabsContent>

              <TabsContent value='qq' className={oauthTabContentClassName}>
                <FormField
                  control={form.control}
                  name='QQAuthEnabled'
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{t('Enable QQ Account Binding')}</FormLabel>
                        <FormDescription>
                          {t('Allow users to bind QQ accounts')}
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

                <FormField
                  control={form.control}
                  name='QQCallbackAddress'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('QQ Service Address')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('https://qq-service.example.com')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='QQCallbackAccessToken'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('QQ Callback Access Token')}</FormLabel>
                      <FormControl>
                        <Input
                          type='password'
                          placeholder={t(
                            'Sensitive information is not returned by the server'
                          )}
                          autoComplete='new-password'
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='QQNumber'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('QQ Number')}</FormLabel>
                      <FormControl>
                        <Input autoComplete='off' {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='QQAdminNumber'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Admin QQ')}</FormLabel>
                      <FormControl>
                        <Input autoComplete='off' {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='QQNotificationGroup'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Notification Group')}</FormLabel>
                      <FormControl>
                        <Input autoComplete='off' {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <div className='flex min-w-0 flex-col gap-2 lg:col-span-2'>
                  <div className='flex min-w-0 flex-col gap-1'>
                    <h4 className='text-sm font-medium'>
                      {t('QQ Group Change Notifications')}
                    </h4>
                    <p className='text-muted-foreground text-xs'>
                      {t(
                        'Choose which group change events are pushed to QQ and where they are sent.'
                      )}
                    </p>
                  </div>

                  <FormField
                    control={form.control}
                    name='qq_group_change_notify_setting.group_ratio_change_enabled'
                    render={({ field }) => (
                      <SettingsSwitchItem>
                        <SettingsSwitchContent>
                          <FormLabel>{t('Group ratio change push')}</FormLabel>
                          <FormDescription>
                            {t('Push when group billing ratios change')}
                          </FormDescription>
                        </SettingsSwitchContent>
                        <div className='flex flex-wrap items-center justify-end gap-3'>
                          <FormField
                            control={form.control}
                            name='qq_group_change_notify_setting.group_ratio_change_target'
                            render={({ field: targetField }) => (
                              <QQNotifyTargetField
                                value={targetField.value}
                                onChange={targetField.onChange}
                                disabled={!field.value}
                              />
                            )}
                          />
                          <FormControl>
                            <Switch
                              checked={field.value}
                              onCheckedChange={field.onChange}
                            />
                          </FormControl>
                        </div>
                      </SettingsSwitchItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='qq_group_change_notify_setting.binding_change_enabled'
                    render={({ field }) => (
                      <SettingsSwitchItem>
                        <SettingsSwitchContent>
                          <FormLabel>{t('Binding change push')}</FormLabel>
                          <FormDescription>
                            {t(
                              'Push when upstream group ratio bindings change'
                            )}
                          </FormDescription>
                        </SettingsSwitchContent>
                        <div className='flex flex-wrap items-center justify-end gap-3'>
                          <FormField
                            control={form.control}
                            name='qq_group_change_notify_setting.binding_change_target'
                            render={({ field: targetField }) => (
                              <QQNotifyTargetField
                                value={targetField.value}
                                onChange={targetField.onChange}
                                disabled={!field.value}
                              />
                            )}
                          />
                          <FormControl>
                            <Switch
                              checked={field.value}
                              onCheckedChange={field.onChange}
                            />
                          </FormControl>
                        </div>
                      </SettingsSwitchItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='qq_group_change_notify_setting.user_usable_group_change_enabled'
                    render={({ field }) => (
                      <SettingsSwitchItem>
                        <SettingsSwitchContent>
                          <FormLabel>
                            {t('User group state change push')}
                          </FormLabel>
                          <FormDescription>
                            {t(
                              'Push when groups are added, deleted, enabled, disabled, or descriptions change'
                            )}
                          </FormDescription>
                        </SettingsSwitchContent>
                        <div className='flex flex-wrap items-center justify-end gap-3'>
                          <FormField
                            control={form.control}
                            name='qq_group_change_notify_setting.user_usable_group_change_target'
                            render={({ field: targetField }) => (
                              <QQNotifyTargetField
                                value={targetField.value}
                                onChange={targetField.onChange}
                                disabled={!field.value}
                              />
                            )}
                          />
                          <FormControl>
                            <Switch
                              checked={field.value}
                              onCheckedChange={field.onChange}
                            />
                          </FormControl>
                        </div>
                      </SettingsSwitchItem>
                    )}
                  />

                  {(
                    [
                      {
                        event: 'fingerprint_mismatch',
                        label: t('Fingerprint mismatch push'),
                        description: t(
                          'Notify when a scheduled fingerprint check finds a different model as the closest match or the reply lacks language model characteristics'
                        ),
                      },
                      {
                        event: 'degradation_mismatch',
                        label: t('channels.degradation.notify'),
                        description: t('channels.degradation.notifyHint'),
                      },
                    ] as const
                  ).map(({ event, label, description }) => (
                    <FormField
                      control={form.control}
                      key={event}
                      name={`qq_group_change_notify_setting.${event}_enabled`}
                      render={({ field }) => (
                        <SettingsSwitchItem>
                          <SettingsSwitchContent>
                            <FormLabel>{label}</FormLabel>
                            <FormDescription>{description}</FormDescription>
                          </SettingsSwitchContent>
                          <div className='flex flex-wrap items-center justify-end gap-3'>
                            <FormField
                              control={form.control}
                              name={`qq_group_change_notify_setting.${event}_target`}
                              render={({ field: targetField }) => (
                                <QQNotifyTargetField
                                  value={targetField.value}
                                  onChange={targetField.onChange}
                                  disabled={!field.value}
                                />
                              )}
                            />
                            <FormControl>
                              <Switch
                                checked={field.value}
                                onCheckedChange={field.onChange}
                              />
                            </FormControl>
                          </div>
                        </SettingsSwitchItem>
                      )}
                    />
                  ))}
                </div>

                <FormField
                  control={form.control}
                  name='QQFriendLink'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('QQ Friend Link')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t('https://qm.qq.com/q/iEXjxDoSrK')}
                          autoComplete='off'
                          {...field}
                        />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'Used by the QQ binding dialog to open the add-friend link.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </TabsContent>
            </Tabs>
          </SettingsForm>
        </Form>
      </SettingsSection>
    </>
  )
}
