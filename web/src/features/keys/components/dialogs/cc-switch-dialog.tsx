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
import { useState, useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronDown } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { getUserModels } from '@/lib/api'
import type { CCSwitchPreferences } from '@/lib/cc-switch'
import { openWithConfirmation } from '@/lib/confirmed-navigation'
import { useCCSwitchForm } from '@/hooks/use-cc-switch-form'
import { useStatus } from '@/hooks/use-status'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from '@/components/ui/collapsible'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { CCSwitchFields } from '@/components/cc-switch-fields'
import { OptionCombobox } from '@/components/option-combobox'
import { getAccessToken } from '@/features/profile/api'
import { getTokenCCSwitch } from '../../api'
import { buildCCSwitchURL } from '../../lib/cc-switch'

const APP_CONFIGS = {
  claude: {
    label: 'Claude',
    modelFields: [
      { key: 'model', labelKey: 'Primary Model', required: true },
      { key: 'haikuModel', labelKey: 'Haiku Model', required: false },
      { key: 'sonnetModel', labelKey: 'Sonnet Model', required: false },
      { key: 'opusModel', labelKey: 'Opus Model', required: false },
    ],
  },
  codex: {
    label: 'Codex',
    modelFields: [],
  },
  gemini: {
    label: 'Gemini',
    modelFields: [{ key: 'model', labelKey: 'Primary Model', required: true }],
  },
} as const

type AppType = keyof typeof APP_CONFIGS

function normalizeBaseUrl(url?: string): string {
  return (url || '').trim().replace(/\/+$/, '')
}

function getServerAddress(status?: Record<string, unknown> | null): string {
  const statusAddress =
    typeof status?.server_address === 'string'
      ? status.server_address
      : typeof (status?.data as Record<string, unknown> | undefined)
            ?.server_address === 'string'
        ? ((status?.data as Record<string, unknown>).server_address as string)
        : ''
  if (statusAddress) return normalizeBaseUrl(statusAddress)

  try {
    const raw = localStorage.getItem('status')
    if (raw) {
      const status = JSON.parse(raw)
      if (status.server_address) return normalizeBaseUrl(status.server_address)
    }
  } catch {
    /* empty */
  }
  return normalizeBaseUrl(window.location.origin)
}

function getApiInfoBaseUrls(status?: Record<string, unknown> | null) {
  const directApiInfo = status?.api_info
  const nestedApiInfo = (status?.data as Record<string, unknown> | undefined)
    ?.api_info
  const apiInfo = Array.isArray(directApiInfo)
    ? directApiInfo
    : Array.isArray(nestedApiInfo)
      ? nestedApiInfo
      : []

  return apiInfo
    .map((item) => {
      const apiInfoItem = item as Record<string, unknown>
      const url =
        typeof apiInfoItem.url === 'string'
          ? normalizeBaseUrl(apiInfoItem.url)
          : ''
      const route =
        typeof apiInfoItem.route === 'string' ? apiInfoItem.route.trim() : ''
      const description =
        typeof apiInfoItem.description === 'string'
          ? apiInfoItem.description.trim()
          : ''
      return {
        value: url,
        label: [route, description].filter(Boolean).join(' - ') || url,
        isDefault: Boolean(apiInfoItem.is_default),
      }
    })
    .filter((item) => item.value)
}

function getDefaultBaseUrl(status?: Record<string, unknown> | null): string {
  return (
    getApiInfoBaseUrls(status).find((item) => item.isDefault)?.value ||
    getServerAddress(status)
  )
}

function buildDefaultName(apiKeyName?: string): string {
  const trimmedName = apiKeyName?.trim()
  return `大猫猫站-${trimmedName || 'API Key'}`
}

interface Props {
  onOpenChange: (open: boolean) => void
  tokenId: number
  tokenKey: string
  tokenName?: string
}

export function CCSwitchDialog(props: Props) {
  const { t } = useTranslation()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const profile = useQuery({
    queryKey: ['cc-switch', userId, props.tokenId],
    queryFn: ({ signal }) => getTokenCCSwitch(props.tokenId, signal),
    gcTime: 0,
    refetchOnWindowFocus: false,
    retry: false,
  })
  return (
    <Dialog open onOpenChange={props.onOpenChange}>
      <DialogContent className='max-h-[90dvh] overflow-y-auto sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('CC Switch one-click import')}</DialogTitle>
        </DialogHeader>
        {profile.isPending && <p role='status'>{t('Loading...')}</p>}
        {profile.isError && (
          <div className='flex items-center justify-between gap-2'>
            <p role='alert'>{t('Failed to load profile')}</p>
            <Button variant='outline' onClick={() => void profile.refetch()}>
              {t('Retry')}
            </Button>
          </div>
        )}
        {profile.isSuccess && <ImportForm {...props} profile={profile.data} />}
      </DialogContent>
    </Dialog>
  )
}

function ImportForm(props: Props & { profile: CCSwitchPreferences | null }) {
  const { t } = useTranslation()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const { status } = useStatus()
  const [app, setApp] = useState<AppType>(props.profile ? 'codex' : 'claude')
  const [advanced, setAdvanced] = useState(!props.profile)
  const codex = useCCSwitchForm(props.profile)
  const [name, setName] = useState<string>(() =>
    buildDefaultName(props.tokenName)
  )
  const [models, setModels] = useState<Record<string, string>>({})
  const [selectedBaseUrl, setBaseUrl] = useState<string>()
  const baseUrl = selectedBaseUrl ?? getDefaultBaseUrl(status)
  const [isSubmitting, setIsSubmitting] = useState(false)

  const { data: modelsData } = useQuery({
    queryKey: ['user-models-ccswitch', userId],
    queryFn: getUserModels,
    enabled: !!userId && advanced,
    staleTime: 5 * 60 * 1000,
  })

  const modelOptions = useMemo(() => {
    const items = modelsData?.data ?? []
    return items.map((m) => ({ value: m, label: m }))
  }, [modelsData?.data])

  const baseUrlOptions = useMemo(() => {
    const serverAddress = getServerAddress(status)
    const options = [
      {
        value: serverAddress,
        label: `${t('Current domain')} (${serverAddress})`,
      },
      ...getApiInfoBaseUrls(status).map((item) => ({
        value: item.value,
        label: `${item.label} (${item.value})`,
      })),
    ]
    const seen = new Set<string>()
    return options.filter((item) => {
      if (!item.value || seen.has(item.value)) return false
      seen.add(item.value)
      return true
    })
  }, [status, t])

  const currentConfig = APP_CONFIGS[app]

  const handleAppChange = (val: string) => {
    const appVal = val as AppType
    setApp(appVal)
    setModels({})
  }

  const submit = async (prefs?: CCSwitchPreferences) => {
    if (!prefs && !models.model?.trim()) {
      setAdvanced(true)
      toast.warning(t('Please select a primary model'))
      return
    }
    const key = props.tokenKey.startsWith('sk-')
      ? props.tokenKey
      : `sk-${props.tokenKey}`
    if (!userId) {
      toast.error(t('Failed to load profile'))
      return
    }

    setIsSubmitting(true)
    try {
      const response = await getAccessToken()
      const accessToken = response.data
      if (!accessToken) {
        toast.error(response.message || t('No token found.'))
        return
      }

      const url = buildCCSwitchURL(
        app,
        name.trim() || buildDefaultName(props.tokenName),
        Object.fromEntries(
          Object.entries(models).map(([key, value]) => [key, value.trim()])
        ),
        key,
        accessToken,
        userId,
        baseUrl,
        prefs
      )
      if (!(await openWithConfirmation(url, '_blank'))) return
      props.onOpenChange(false)
    } catch {
      toast.error(t('Failed to load profile'))
    } finally {
      setIsSubmitting(false)
    }
  }

  function handleSubmit() {
    if (app === 'codex') {
      void codex.handleSubmit(
        (values) => submit(values),
        () => setAdvanced(true)
      )()
    } else {
      void submit()
    }
  }

  return (
    <>
      <div className='space-y-4'>
        <div className='space-y-2'>
          <Label htmlFor='cc-switch-base-url'>{t('Base URL')}</Label>
          <OptionCombobox
            id='cc-switch-base-url'
            options={baseUrlOptions}
            value={baseUrl}
            onValueChange={setBaseUrl}
            placeholder={t('Base URL')}
            emptyText={t('No data')}
          />
        </div>

        <Collapsible open={advanced} onOpenChange={setAdvanced}>
          <CollapsibleTrigger className='group flex w-full cursor-pointer items-center gap-2 rounded-md py-1 text-sm font-medium'>
            {t('Advanced')}
            <ChevronDown className='size-4 transition-transform group-data-open:rotate-180' />
          </CollapsibleTrigger>
          <CollapsibleContent className='space-y-4 pt-3'>
            <div className='space-y-2'>
              <Label id='cc-switch-application'>{t('Application')}</Label>
              <RadioGroup
                aria-labelledby='cc-switch-application'
                value={app}
                onValueChange={handleAppChange}
                className='flex gap-4'
              >
                {(
                  Object.entries(APP_CONFIGS) as [
                    AppType,
                    (typeof APP_CONFIGS)[AppType],
                  ][]
                ).map(([key, cfg]) => (
                  <div key={key} className='flex items-center gap-2'>
                    <RadioGroupItem value={key} id={`app-${key}`} />
                    <Label htmlFor={`app-${key}`} className='cursor-pointer'>
                      {cfg.label}
                    </Label>
                  </div>
                ))}
              </RadioGroup>
            </div>

            <div className='space-y-2'>
              <Label htmlFor='cc-switch-name'>{t('Name')}</Label>
              <Input
                id='cc-switch-name'
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder={buildDefaultName(props.tokenName)}
              />
            </div>

            {app === 'codex' && (
              <CCSwitchFields form={codex} models={modelOptions} />
            )}
            {currentConfig.modelFields.map((field) => (
              <div key={field.key} className='space-y-2'>
                <Label htmlFor={'cc-switch-' + field.key}>
                  {t(field.labelKey)}
                  {field.required && (
                    <span className='text-destructive ml-0.5'>*</span>
                  )}
                </Label>
                <OptionCombobox
                  id={'cc-switch-' + field.key}
                  allowCustomValue
                  options={modelOptions}
                  value={models[field.key] || ''}
                  onValueChange={(v) =>
                    setModels((prev) => ({ ...prev, [field.key]: v }))
                  }
                  placeholder={t('Select or enter model name')}
                  emptyText={t('No models found')}
                />
              </div>
            ))}
          </CollapsibleContent>
        </Collapsible>
      </div>

      <DialogFooter>
        <Button variant='outline' onClick={() => props.onOpenChange(false)}>
          {t('Cancel')}
        </Button>
        <Button onClick={handleSubmit} disabled={isSubmitting}>
          {isSubmitting ? t('Loading...') : t('CC Switch one-click import')}
        </Button>
      </DialogFooter>
    </>
  )
}
