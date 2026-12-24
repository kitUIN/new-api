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
import { useCallback, useEffect, useRef, useState } from 'react'
import * as z from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { groupOpeningHoursSchema } from '@/features/system-settings/models/group-opening-hours'
import { groupTimedRatiosSchema } from '@/features/system-settings/models/group-timed-ratios'
import { subscriptionModelRatiosSchema } from '@/features/system-settings/models/subscription-model-ratios'
import { resetModelRatios } from '../api'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import { groupDrawingResolutionsSchema } from './group-drawing-resolutions'
import { GroupRatioForm } from './group-ratio-form'
import { ModelRatioForm } from './model-ratio-form'
import { ToolPriceSettings } from './tool-price-settings'
import { UpstreamRatioSync } from './upstream-ratio-sync'
import {
  formatJsonForTextarea,
  normalizeJsonString,
  validateJsonString,
} from './utils'

const modelSchema = z.object({
  ModelPrice: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  ModelRatio: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  CacheRatio: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  CreateCacheRatio: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  CompletionRatio: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  ImageRatio: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  AudioRatio: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  AudioCompletionRatio: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  ExposeRatioEnabled: z.boolean(),
  BillingMode: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  BillingExpr: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
})

const groupSchema = z.object({
  GroupRatio: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  TopupGroupRatio: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  UserUsableGroups: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  GroupGroupRatio: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  GroupTypes: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  GroupDrawingResolutions: groupDrawingResolutionsSchema,
  GroupOpeningHours: groupOpeningHoursSchema,
  SubscriptionModelRatios: subscriptionModelRatiosSchema,
  GroupTimedRatios: groupTimedRatiosSchema,
  GroupCombinations: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  AutoGroups: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value, {
      predicate: (parsed) =>
        Array.isArray(parsed) &&
        parsed.every((item) => typeof item === 'string'),
      predicateMessage: 'Expected a JSON array of group identifiers',
    })
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON array',
      })
    }
  }),
  AutoGroupOrderType: z.enum(['priority', 'ratio_asc']),
  DefaultUseAutoGroup: z.boolean(),
  RuleAutoGroupsEnabled: z.boolean(),
  GroupOverflowAtCapacityEnabled: z.boolean(),
  SessionRerouteOnTokenGroupChangeEnabled: z.boolean(),
  GroupSpecialUsableGroup: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
  UpstreamGroupRatioBindings: z.string().superRefine((value, ctx) => {
    const result = validateJsonString(value)
    if (!result.valid) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        message: result.message || 'Invalid JSON',
      })
    }
  }),
})

type ModelFormValues = z.infer<typeof modelSchema>
type GroupFormValues = z.infer<typeof groupSchema>
type RatioTabId = 'models' | 'groups' | 'tool-prices' | 'upstream-sync'

function isStringRecord(value: unknown): value is Record<string, string> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    return false
  }
  return Object.values(value).every((item) => typeof item === 'string')
}

function normalizeBillingModeForExpressions(
  billingMode: string,
  billingExpr: string
): string {
  let modeMap: Record<string, string>
  let exprMap: Record<string, string>
  try {
    const parsedMode = billingMode ? JSON.parse(billingMode) : {}
    const parsedExpr = JSON.parse(billingExpr)
    if (!isStringRecord(parsedMode) || !isStringRecord(parsedExpr)) {
      return billingMode
    }
    modeMap = parsedMode
    exprMap = parsedExpr
  } catch {
    return billingMode
  }

  let changed = false
  Object.entries(exprMap).forEach(([modelName, expr]) => {
    if (typeof expr === 'string' && expr.trim() !== '') {
      if (modeMap[modelName] !== 'tiered_expr') {
        modeMap[modelName] = 'tiered_expr'
        changed = true
      }
    }
  })

  return changed ? JSON.stringify(modeMap) : billingMode
}

function preserveBoundGroupRatios(
  nextGroupRatio: string,
  currentGroupRatio: string,
  bindings: string
): string {
  try {
    const ratioMap = JSON.parse(nextGroupRatio || '{}') as Record<
      string,
      number
    >
    const bindingMap = JSON.parse(bindings || '{}') as Record<string, unknown>
    const currentMap = JSON.parse(currentGroupRatio || '{}') as Record<
      string,
      number
    >
    Object.keys(bindingMap).forEach((group) => {
      if (Object.prototype.hasOwnProperty.call(currentMap, group)) {
        ratioMap[group] = currentMap[group]
      }
    })
    return JSON.stringify(ratioMap)
  } catch {
    return nextGroupRatio
  }
}

type RatioSettingsCardProps = {
  modelDefaults: ModelFormValues
  groupDefaults: GroupFormValues
  toolPricesDefault: string
  titleKey?: string
  visibleTabs?: RatioTabId[]
}

export function RatioSettingsCard({
  modelDefaults,
  groupDefaults,
  toolPricesDefault,
  titleKey = 'Pricing Ratios',
  visibleTabs = ['models', 'groups', 'tool-prices', 'upstream-sync'],
}: RatioSettingsCardProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const queryClient = useQueryClient()
  const [confirmOpen, setConfirmOpen] = useState(false)

  const resetMutation = useMutation({
    mutationFn: resetModelRatios,
    onSuccess: (data) => {
      if (data.success) {
        toast.success(t('Model prices reset successfully'))
        queryClient.invalidateQueries({ queryKey: ['system-options'] })
        setConfirmOpen(false)
      } else {
        toast.error(data.message || t('Failed to reset model ratios'))
      }
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to reset model ratios'))
    },
  })

  const modelNormalizedDefaults = useRef({
    ModelPrice: normalizeJsonString(modelDefaults.ModelPrice),
    ModelRatio: normalizeJsonString(modelDefaults.ModelRatio),
    CacheRatio: normalizeJsonString(modelDefaults.CacheRatio),
    CreateCacheRatio: normalizeJsonString(modelDefaults.CreateCacheRatio),
    CompletionRatio: normalizeJsonString(modelDefaults.CompletionRatio),
    ImageRatio: normalizeJsonString(modelDefaults.ImageRatio),
    AudioRatio: normalizeJsonString(modelDefaults.AudioRatio),
    AudioCompletionRatio: normalizeJsonString(
      modelDefaults.AudioCompletionRatio
    ),
    ExposeRatioEnabled: modelDefaults.ExposeRatioEnabled,
    BillingMode: normalizeJsonString(modelDefaults.BillingMode),
    BillingExpr: normalizeJsonString(modelDefaults.BillingExpr),
  })

  const groupNormalizedDefaults = useRef({
    GroupRatio: normalizeJsonString(groupDefaults.GroupRatio),
    TopupGroupRatio: normalizeJsonString(groupDefaults.TopupGroupRatio),
    UserUsableGroups: normalizeJsonString(groupDefaults.UserUsableGroups),
    GroupGroupRatio: normalizeJsonString(groupDefaults.GroupGroupRatio),
    GroupTypes: normalizeJsonString(groupDefaults.GroupTypes),
    GroupDrawingResolutions: normalizeJsonString(
      groupDefaults.GroupDrawingResolutions
    ),
    GroupOpeningHours: normalizeJsonString(groupDefaults.GroupOpeningHours),
    SubscriptionModelRatios: normalizeJsonString(
      groupDefaults.SubscriptionModelRatios
    ),
    GroupTimedRatios: normalizeJsonString(groupDefaults.GroupTimedRatios),
    GroupCombinations: normalizeJsonString(groupDefaults.GroupCombinations),
    AutoGroups: normalizeJsonString(groupDefaults.AutoGroups),
    AutoGroupOrderType: groupDefaults.AutoGroupOrderType,
    DefaultUseAutoGroup: groupDefaults.DefaultUseAutoGroup,
    RuleAutoGroupsEnabled: groupDefaults.RuleAutoGroupsEnabled,
    GroupOverflowAtCapacityEnabled:
      groupDefaults.GroupOverflowAtCapacityEnabled,
    SessionRerouteOnTokenGroupChangeEnabled:
      groupDefaults.SessionRerouteOnTokenGroupChangeEnabled,
    GroupSpecialUsableGroup: normalizeJsonString(
      groupDefaults.GroupSpecialUsableGroup
    ),
    UpstreamGroupRatioBindings: normalizeJsonString(
      groupDefaults.UpstreamGroupRatioBindings
    ),
  })

  const modelForm = useForm<ModelFormValues>({
    resolver: zodResolver(modelSchema),
    mode: 'onChange',
    defaultValues: {
      ...modelDefaults,
      ModelPrice: formatJsonForTextarea(modelDefaults.ModelPrice),
      ModelRatio: formatJsonForTextarea(modelDefaults.ModelRatio),
      CacheRatio: formatJsonForTextarea(modelDefaults.CacheRatio),
      CreateCacheRatio: formatJsonForTextarea(modelDefaults.CreateCacheRatio),
      CompletionRatio: formatJsonForTextarea(modelDefaults.CompletionRatio),
      ImageRatio: formatJsonForTextarea(modelDefaults.ImageRatio),
      AudioRatio: formatJsonForTextarea(modelDefaults.AudioRatio),
      AudioCompletionRatio: formatJsonForTextarea(
        modelDefaults.AudioCompletionRatio
      ),
      BillingMode: formatJsonForTextarea(modelDefaults.BillingMode),
      BillingExpr: formatJsonForTextarea(modelDefaults.BillingExpr),
    },
  })

  const groupForm = useForm<GroupFormValues>({
    resolver: zodResolver(groupSchema),
    mode: 'onChange',
    defaultValues: {
      ...groupDefaults,
      GroupRatio: formatJsonForTextarea(groupDefaults.GroupRatio),
      TopupGroupRatio: formatJsonForTextarea(groupDefaults.TopupGroupRatio),
      UserUsableGroups: formatJsonForTextarea(groupDefaults.UserUsableGroups),
      GroupGroupRatio: formatJsonForTextarea(groupDefaults.GroupGroupRatio),
      GroupTypes: formatJsonForTextarea(groupDefaults.GroupTypes),
      GroupDrawingResolutions: formatJsonForTextarea(
        groupDefaults.GroupDrawingResolutions
      ),
      GroupOpeningHours: formatJsonForTextarea(groupDefaults.GroupOpeningHours),
      SubscriptionModelRatios: formatJsonForTextarea(
        groupDefaults.SubscriptionModelRatios
      ),
      GroupTimedRatios: formatJsonForTextarea(groupDefaults.GroupTimedRatios),
      GroupCombinations: formatJsonForTextarea(groupDefaults.GroupCombinations),
      AutoGroups: formatJsonForTextarea(groupDefaults.AutoGroups),
      GroupSpecialUsableGroup: formatJsonForTextarea(
        groupDefaults.GroupSpecialUsableGroup
      ),
      UpstreamGroupRatioBindings: formatJsonForTextarea(
        groupDefaults.UpstreamGroupRatioBindings
      ),
    },
  })

  useEffect(() => {
    modelNormalizedDefaults.current = {
      ModelPrice: normalizeJsonString(modelDefaults.ModelPrice),
      ModelRatio: normalizeJsonString(modelDefaults.ModelRatio),
      CacheRatio: normalizeJsonString(modelDefaults.CacheRatio),
      CreateCacheRatio: normalizeJsonString(modelDefaults.CreateCacheRatio),
      CompletionRatio: normalizeJsonString(modelDefaults.CompletionRatio),
      ImageRatio: normalizeJsonString(modelDefaults.ImageRatio),
      AudioRatio: normalizeJsonString(modelDefaults.AudioRatio),
      AudioCompletionRatio: normalizeJsonString(
        modelDefaults.AudioCompletionRatio
      ),
      ExposeRatioEnabled: modelDefaults.ExposeRatioEnabled,
      BillingMode: normalizeJsonString(modelDefaults.BillingMode),
      BillingExpr: normalizeJsonString(modelDefaults.BillingExpr),
    }

    modelForm.reset({
      ...modelDefaults,
      ModelPrice: formatJsonForTextarea(modelDefaults.ModelPrice),
      ModelRatio: formatJsonForTextarea(modelDefaults.ModelRatio),
      CacheRatio: formatJsonForTextarea(modelDefaults.CacheRatio),
      CreateCacheRatio: formatJsonForTextarea(modelDefaults.CreateCacheRatio),
      CompletionRatio: formatJsonForTextarea(modelDefaults.CompletionRatio),
      ImageRatio: formatJsonForTextarea(modelDefaults.ImageRatio),
      AudioRatio: formatJsonForTextarea(modelDefaults.AudioRatio),
      AudioCompletionRatio: formatJsonForTextarea(
        modelDefaults.AudioCompletionRatio
      ),
      BillingMode: formatJsonForTextarea(modelDefaults.BillingMode),
      BillingExpr: formatJsonForTextarea(modelDefaults.BillingExpr),
    })
  }, [modelDefaults, modelForm])

  useEffect(() => {
    groupNormalizedDefaults.current = {
      GroupRatio: normalizeJsonString(groupDefaults.GroupRatio),
      TopupGroupRatio: normalizeJsonString(groupDefaults.TopupGroupRatio),
      UserUsableGroups: normalizeJsonString(groupDefaults.UserUsableGroups),
      GroupGroupRatio: normalizeJsonString(groupDefaults.GroupGroupRatio),
      GroupTypes: normalizeJsonString(groupDefaults.GroupTypes),
      GroupDrawingResolutions: normalizeJsonString(
        groupDefaults.GroupDrawingResolutions
      ),
      GroupOpeningHours: normalizeJsonString(groupDefaults.GroupOpeningHours),
      SubscriptionModelRatios: normalizeJsonString(
        groupDefaults.SubscriptionModelRatios
      ),
      GroupTimedRatios: normalizeJsonString(groupDefaults.GroupTimedRatios),
      GroupCombinations: normalizeJsonString(groupDefaults.GroupCombinations),
      AutoGroups: normalizeJsonString(groupDefaults.AutoGroups),
      AutoGroupOrderType: groupDefaults.AutoGroupOrderType,
      DefaultUseAutoGroup: groupDefaults.DefaultUseAutoGroup,
      RuleAutoGroupsEnabled: groupDefaults.RuleAutoGroupsEnabled,
      GroupOverflowAtCapacityEnabled:
        groupDefaults.GroupOverflowAtCapacityEnabled,
      SessionRerouteOnTokenGroupChangeEnabled:
        groupDefaults.SessionRerouteOnTokenGroupChangeEnabled,
      GroupSpecialUsableGroup: normalizeJsonString(
        groupDefaults.GroupSpecialUsableGroup
      ),
      UpstreamGroupRatioBindings: normalizeJsonString(
        groupDefaults.UpstreamGroupRatioBindings
      ),
    }

    groupForm.reset({
      ...groupDefaults,
      GroupRatio: formatJsonForTextarea(groupDefaults.GroupRatio),
      TopupGroupRatio: formatJsonForTextarea(groupDefaults.TopupGroupRatio),
      UserUsableGroups: formatJsonForTextarea(groupDefaults.UserUsableGroups),
      GroupGroupRatio: formatJsonForTextarea(groupDefaults.GroupGroupRatio),
      GroupTypes: formatJsonForTextarea(groupDefaults.GroupTypes),
      GroupDrawingResolutions: formatJsonForTextarea(
        groupDefaults.GroupDrawingResolutions
      ),
      GroupOpeningHours: formatJsonForTextarea(groupDefaults.GroupOpeningHours),
      SubscriptionModelRatios: formatJsonForTextarea(
        groupDefaults.SubscriptionModelRatios
      ),
      GroupTimedRatios: formatJsonForTextarea(groupDefaults.GroupTimedRatios),
      GroupCombinations: formatJsonForTextarea(groupDefaults.GroupCombinations),
      AutoGroups: formatJsonForTextarea(groupDefaults.AutoGroups),
      GroupSpecialUsableGroup: formatJsonForTextarea(
        groupDefaults.GroupSpecialUsableGroup
      ),
      UpstreamGroupRatioBindings: formatJsonForTextarea(
        groupDefaults.UpstreamGroupRatioBindings
      ),
    })
  }, [groupDefaults, groupForm])

  const saveModelRatios = useCallback(
    async (values: ModelFormValues) => {
      const normalizedBillingExpr = normalizeJsonString(values.BillingExpr)
      const normalized = {
        ModelPrice: normalizeJsonString(values.ModelPrice),
        ModelRatio: normalizeJsonString(values.ModelRatio),
        CacheRatio: normalizeJsonString(values.CacheRatio),
        CreateCacheRatio: normalizeJsonString(values.CreateCacheRatio),
        CompletionRatio: normalizeJsonString(values.CompletionRatio),
        ImageRatio: normalizeJsonString(values.ImageRatio),
        AudioRatio: normalizeJsonString(values.AudioRatio),
        AudioCompletionRatio: normalizeJsonString(values.AudioCompletionRatio),
        ExposeRatioEnabled: values.ExposeRatioEnabled,
        BillingMode: normalizeBillingModeForExpressions(
          normalizeJsonString(values.BillingMode),
          normalizedBillingExpr
        ),
        BillingExpr: normalizedBillingExpr,
      }

      const apiKeyMap: Record<string, string> = {
        BillingMode: 'billing_setting.billing_mode',
        BillingExpr: 'billing_setting.billing_expr',
      }

      const updates = (
        Object.keys(normalized) as Array<keyof ModelFormValues>
      ).filter(
        (key) => normalized[key] !== modelNormalizedDefaults.current[key]
      )

      if (updates.length === 0) {
        toast.info(t('No model price changes to save'))
        return
      }

      for (const key of updates) {
        const apiKey = apiKeyMap[key as string] || (key as string)
        await updateOption.mutateAsync({ key: apiKey, value: normalized[key] })
      }
    },
    [t, updateOption]
  )

  const saveGroupRatios = useCallback(
    async (values: GroupFormValues) => {
      const normalizedBindings = normalizeJsonString(
        values.UpstreamGroupRatioBindings
      )
      const normalized = {
        GroupRatio: preserveBoundGroupRatios(
          normalizeJsonString(values.GroupRatio),
          groupNormalizedDefaults.current.GroupRatio,
          normalizedBindings
        ),
        TopupGroupRatio: normalizeJsonString(values.TopupGroupRatio),
        UserUsableGroups: normalizeJsonString(values.UserUsableGroups),
        GroupGroupRatio: normalizeJsonString(values.GroupGroupRatio),
        GroupTypes: normalizeJsonString(values.GroupTypes),
        GroupDrawingResolutions: normalizeJsonString(
          values.GroupDrawingResolutions
        ),
        GroupOpeningHours: normalizeJsonString(values.GroupOpeningHours),
        SubscriptionModelRatios: normalizeJsonString(
          values.SubscriptionModelRatios
        ),
        GroupTimedRatios: normalizeJsonString(values.GroupTimedRatios),
        GroupCombinations: normalizeJsonString(values.GroupCombinations),
        AutoGroups: normalizeJsonString(values.AutoGroups),
        AutoGroupOrderType: values.AutoGroupOrderType,
        DefaultUseAutoGroup: values.DefaultUseAutoGroup,
        RuleAutoGroupsEnabled: values.RuleAutoGroupsEnabled,
        GroupOverflowAtCapacityEnabled: values.GroupOverflowAtCapacityEnabled,
        SessionRerouteOnTokenGroupChangeEnabled:
          values.SessionRerouteOnTokenGroupChangeEnabled,
        GroupSpecialUsableGroup: normalizeJsonString(
          values.GroupSpecialUsableGroup
        ),
        UpstreamGroupRatioBindings: normalizedBindings,
      }

      // Map form field names to API keys (most are 1:1, except GroupSpecialUsableGroup)
      const apiKeyMap: Record<string, string> = {
        GroupSpecialUsableGroup:
          'group_ratio_setting.group_special_usable_group',
        UpstreamGroupRatioBindings:
          'group_ratio_setting.upstream_group_ratio_bindings',
        GroupDrawingResolutions:
          'group_ratio_setting.group_drawing_resolutions',
        GroupOpeningHours: 'group_ratio_setting.group_opening_hours',
        SubscriptionModelRatios:
          'group_ratio_setting.subscription_model_ratios',
        GroupTimedRatios: 'group_ratio_setting.group_timed_ratios',
        GroupCombinations: 'group_ratio_setting.group_combinations',
      }

      const updates = (
        Object.keys(normalized) as Array<keyof typeof normalized>
      ).filter(
        (key) => normalized[key] !== groupNormalizedDefaults.current[key]
      )
      updates.sort((left, right) => {
        // Release upstream locks before saving deleted groups.
        if (left === 'UpstreamGroupRatioBindings') return -1
        if (right === 'UpstreamGroupRatioBindings') return 1
        if (left === 'UserUsableGroups') return -1
        if (right === 'UserUsableGroups') return 1
        return 0
      })

      for (const key of updates) {
        const apiKey = apiKeyMap[key] || key
        const response = await updateOption.mutateAsync({
          key: apiKey,
          value: normalized[key],
        })
        if (!response.success) throw new Error(response.message)
      }

      if (updates.length > 0) {
        queryClient.invalidateQueries({ queryKey: ['user-groups'] })
      }
    },
    [queryClient, updateOption]
  )

  const handleResetRatios = useCallback(() => {
    setConfirmOpen(true)
  }, [])

  const { mutate: resetMutate } = resetMutation
  const handleConfirmReset = useCallback(() => {
    resetMutate()
  }, [resetMutate])

  const tabLabels: Record<RatioTabId, string> = {
    models: 'Model prices',
    groups: 'Group ratios',
    'tool-prices': 'Tool prices',
    'upstream-sync': 'Upstream price sync',
  }
  const tabsGridClass =
    {
      1: 'grid-cols-1',
      2: 'grid-cols-2',
      3: 'grid-cols-3',
      4: 'grid-cols-4',
    }[visibleTabs.length] ?? 'grid-cols-4'
  const defaultTab = visibleTabs[0] ?? 'models'

  const renderTabContent = (tab: RatioTabId) => {
    if (tab === 'models') {
      return (
        <ModelRatioForm
          form={modelForm}
          onSave={saveModelRatios}
          onReset={handleResetRatios}
          isSaving={updateOption.isPending}
          isResetting={resetMutation.isPending}
          groupRatio={groupForm.watch('GroupRatio')}
          userUsableGroups={groupForm.watch('UserUsableGroups')}
        />
      )
    }
    if (tab === 'groups') {
      return (
        <GroupRatioForm
          form={groupForm}
          onSave={saveGroupRatios}
          isSaving={updateOption.isPending}
        />
      )
    }
    if (tab === 'tool-prices') {
      return <ToolPriceSettings defaultValue={toolPricesDefault} />
    }
    return (
      <UpstreamRatioSync
        modelRatios={{
          ModelPrice: modelDefaults.ModelPrice,
          ModelRatio: modelDefaults.ModelRatio,
          CompletionRatio: modelDefaults.CompletionRatio,
          CacheRatio: modelDefaults.CacheRatio,
          CreateCacheRatio: modelDefaults.CreateCacheRatio,
          ImageRatio: modelDefaults.ImageRatio,
          AudioRatio: modelDefaults.AudioRatio,
          AudioCompletionRatio: modelDefaults.AudioCompletionRatio,
          'billing_setting.billing_mode': modelDefaults.BillingMode,
          'billing_setting.billing_expr': modelDefaults.BillingExpr,
        }}
      />
    )
  }

  return (
    <SettingsSection title={t(titleKey)}>
      {visibleTabs.length === 1 ? (
        renderTabContent(defaultTab)
      ) : (
        <Tabs defaultValue={defaultTab} className='space-y-6'>
          <TabsList className={`grid w-full ${tabsGridClass}`}>
            {visibleTabs.map((tab) => (
              <TabsTrigger key={tab} value={tab}>
                {t(tabLabels[tab])}
              </TabsTrigger>
            ))}
          </TabsList>

          {visibleTabs.map((tab) => (
            <TabsContent key={tab} value={tab}>
              {renderTabContent(tab)}
            </TabsContent>
          ))}
        </Tabs>
      )}

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={t('Reset all model prices?')}
        desc={t(
          'This will clear custom pricing ratios and revert to upstream defaults.'
        )}
        destructive
        isLoading={resetMutation.isPending}
        handleConfirm={handleConfirmReset}
        confirmText={t('Reset')}
      />
    </SettingsSection>
  )
}
