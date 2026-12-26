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
import * as z from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { ROLE } from '@/lib/roles'
import { useEditRecord } from '@/hooks/use-edit-record'
import { Alert, AlertDescription } from '@/components/ui/alert'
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
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import {
  SideDrawerSection,
  sideDrawerFormClassName,
  sideDrawerSwitchItemClassName,
} from '@/components/drawer-layout'
import { FormDrawer } from '@/components/form-drawer'
import { JsonEditor } from '@/components/json-editor'
import { TagInput } from '@/components/tag-input'
import { systemOptionsQueryOptions } from '@/features/system-settings/hooks/use-system-options'
import { useUpdateOption } from '@/features/system-settings/hooks/use-update-option'
import {
  priceFields,
  type PriceField,
} from '@/features/system-settings/models/usd-prices'
import { createModel, updateModel, getModel, getVendors } from '../../api'
import { getNameRuleOptions, ENDPOINT_TEMPLATES } from '../../constants'
import { modelsQueryKeys, vendorsQueryKeys, parseModelTags } from '../../lib'
import {
  modelPriceUpdate,
  pricingChange,
  readModelPrices,
  saveModelChanges,
  type ModelPrices,
} from '../../lib/model-pricing-change'
import type { Model } from '../../types'

// Extended schema for ratio configuration (internal form state only)
const extendedModelFormSchema = z.object({
  id: z.number().optional(),
  model_name: z.string().min(1, 'Model name is required'),
  description: z.string(),
  icon: z.string(),
  tags: z.array(z.string()),
  vendor_id: z.number().optional(),
  endpoints: z.string(),
  name_rule: z.number(),
  status: z.boolean(),
  sync_official: z.boolean(),
  pricingMode: z.enum(['per-token', 'per-request']),
  price: z.string().optional(),
  pricing: z.record(z.string(), z.string()),
})

type ExtendedModelFormValues = z.infer<typeof extendedModelFormSchema>

type PricingMode = 'per-token' | 'per-request'
const priceLabels: Record<PriceField, string> = {
  InputPrice: 'Input price',
  OutputPrice: 'Output price',
  CacheReadPrice: 'Cache read price',
  CacheWritePrice: 'Cache write price',
  CacheWrite1hPrice: 'Cache write price (1h)',
  ImagePrice: 'Image input price',
  AudioInputPrice: 'Audio input price',
  AudioOutputPrice: 'Audio output price',
}

type ModelMutateDrawerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  currentRow?: Model | null
}

export function ModelMutateDrawer(props: ModelMutateDrawerProps) {
  if (!props.open) return null
  return <ModelEditor key={props.currentRow?.id ?? 'new'} {...props} />
}

function ModelEditor({
  open,
  currentRow,
  onOpenChange,
}: ModelMutateDrawerProps) {
  const { t } = useTranslation()
  const isEditing = Boolean(currentRow?.id)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [pricingOnly, setPricingOnly] = useState(false)
  const canEditPricing = useAuthStore(
    (state) => (state.auth.user?.role ?? 0) >= ROLE.SUPER_ADMIN
  )
  const detail = useEditRecord(currentRow?.id, getModel)
  const prices = useQuery({
    ...systemOptionsQueryOptions,
    enabled: canEditPricing,
    select: readModelPrices,
  })
  const pricesFailed = canEditPricing && !prices.data && prices.isError
  const submitLabel = isEditing ? t('Update Model') : t('Save changes')
  return (
    <FormDrawer
      open={open}
      onOpenChange={onOpenChange}
      title={isEditing ? t('Edit Model') : t('Create Model')}
      description={
        isEditing
          ? t("Update model configuration and click save when you're done.")
          : t(
              'Add a new model to the system by providing the necessary information.'
            )
      }
      formId='model-form'
      className='sm:max-w-2xl'
      pending={isSubmitting}
      loading={
        (isEditing && detail.isPending) || (canEditPricing && prices.isPending)
      }
      loadFailed={(isEditing && detail.isError) || pricesFailed}
      onRetry={() => {
        if (isEditing && detail.isError) void detail.refetch()
        if (pricesFailed) void prices.refetch()
      }}
      submitLabel={pricingOnly ? t('Retry') : submitLabel}
    >
      <ModelEditorForm
        model={detail.data}
        initialName={currentRow?.model_name}
        onClose={() => onOpenChange(false)}
        setIsSubmitting={setIsSubmitting}
        prices={canEditPricing ? prices.data : undefined}
        pricingOnly={pricingOnly}
        onPricingFailure={() => setPricingOnly(true)}
      />
    </FormDrawer>
  )
}

function ModelEditorForm(props: {
  model?: Model
  initialName?: string
  prices?: ModelPrices
  pricingOnly: boolean
  onPricingFailure: () => void
  onClose: () => void
  setIsSubmitting: (value: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const { model, pricingOnly } = props
  const { data: vendorsData } = useQuery({
    queryKey: vendorsQueryKeys.list({ page_size: 1000 }),
    queryFn: () => getVendors({ page_size: 1000 }),
  })
  const vendors = vendorsData?.data?.items || []
  const updateOption = useUpdateOption({ notify: false })

  // Seed once. A background price refresh must not replace a live draft.
  const [initialPrices] = useState(props.prices)
  const name = model?.model_name ?? props.initialName ?? ''
  const fixed = initialPrices?.fixed[name]
  const tokens = initialPrices?.token[name] ?? {}
  const form = useForm<ExtendedModelFormValues>({
    resolver: zodResolver(extendedModelFormSchema),
    defaultValues: {
      id: model?.id,
      model_name: name,
      description: model?.description || '',
      icon: model?.icon || '',
      tags: model ? parseModelTags(model.tags) : [],
      vendor_id: model?.vendor_id,
      endpoints: model?.endpoints || '',
      name_rule: model?.name_rule ?? 0,
      status: model ? model.status === 1 : true,
      sync_official: model ? model.sync_official === 1 : true,
      pricingMode: fixed != null ? 'per-request' : 'per-token',
      price: fixed?.toString() ?? '',
      pricing: Object.fromEntries(
        Object.entries(tokens).map(([key, value]) => [key, String(value)])
      ),
    },
  })
  const pricingMode = form.watch('pricingMode')

  const onSubmit = async (values: ExtendedModelFormValues) => {
    props.setIsSubmitting(true)
    try {
      if (pricingOnly && !props.prices) throw new Error('Failed to save')
      const {
        price: _price,
        pricing: _pricing,
        pricingMode: _mode,
        ...metadata
      } = values
      const change = props.prices
        ? pricingChange(values, model?.model_name)
        : null
      const needsPricing =
        change &&
        initialPrices &&
        (pricingOnly || modelPriceUpdate(initialPrices, change) !== null)
      const result = await saveModelChanges({
        pricingOnly,
        saveMetadata: async () => {
          const data = {
            ...metadata,
            tags: values.tags.join(','),
            status: values.status ? 1 : 0,
            sync_official: values.sync_official ? 1 : 0,
          }
          const response = model
            ? await updateModel({ ...data, id: model.id })
            : await createModel(data)
          if (!response.success)
            throw new Error(response.message || 'Operation failed')
          void queryClient.invalidateQueries({ queryKey: modelsQueryKeys.all })
        },
        savePrices: async () => {
          if (!change || !needsPricing) return
          const latest = await queryClient.fetchQuery({
            ...systemOptionsQueryOptions,
            staleTime: 0,
          })
          const request = modelPriceUpdate(readModelPrices(latest), change)
          if (request) await updateOption.mutateAsync(request)
        },
      })
      if (result.pricingPending) {
        props.onPricingFailure()
        toast.error(
          result.error instanceof Error
            ? t(result.error.message)
            : t('Failed to save')
        )
        return
      }
      toast.success(t('Saved successfully'))
      props.onClose()
    } catch (error) {
      toast.error(
        error instanceof Error ? t(error.message) : t('Operation failed')
      )
    } finally {
      props.setIsSubmitting(false)
    }
  }

  const handleFillEndpointTemplate = (templateKey: string) => {
    const template = ENDPOINT_TEMPLATES[templateKey]
    if (template) {
      const templateJson = JSON.stringify({ [templateKey]: template }, null, 2)
      form.setValue('endpoints', templateJson)
    }
  }

  return (
    <Form {...form}>
      <form
        id='model-form'
        onSubmit={form.handleSubmit(onSubmit)}
        className={sideDrawerFormClassName()}
      >
        {pricingOnly && (
          <Alert variant='destructive'>
            <AlertDescription>
              {form.getValues('model_name')} ·{' '}
              {t(
                'Model saved. Pricing was not saved. Retry to save pricing only.'
              )}
            </AlertDescription>
          </Alert>
        )}
        {!pricingOnly && (
          <>
            {/* Basic Information */}
            <SideDrawerSection>
              <h3 className='text-sm font-semibold'>
                {t('Basic Information')}
              </h3>

              <FormField
                control={form.control}
                name='model_name'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Model Name *')}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={t('gpt-4, claude-3-opus, etc.')}
                        {...field}
                      />
                    </FormControl>
                    <FormDescription>
                      {t('The unique identifier for this model')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='description'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Description')}</FormLabel>
                    <FormControl>
                      <Textarea
                        placeholder={t('Describe this model...')}
                        rows={3}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='icon'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Icon')}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={t('OpenAI, Anthropic, etc.')}
                        {...field}
                      />
                    </FormControl>
                    <FormDescription className='text-xs'>
                      {t('@lobehub/icons key')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='vendor_id'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Vendor')}</FormLabel>
                    <Select
                      items={[
                        ...vendors.map((vendor) => ({
                          value: String(vendor.id),
                          label: vendor.name,
                        })),
                      ]}
                      onValueChange={(value) =>
                        field.onChange(value ? parseInt(value) : undefined)
                      }
                      value={field.value ? String(field.value) : undefined}
                    >
                      <FormControl>
                        <SelectTrigger>
                          <SelectValue placeholder={t('Select vendor')} />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent alignItemWithTrigger={false}>
                        <SelectGroup>
                          {vendors.map((vendor) => (
                            <SelectItem
                              key={vendor.id}
                              value={String(vendor.id)}
                            >
                              {vendor.name}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='tags'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Tags')}</FormLabel>
                    <FormControl>
                      <TagInput
                        value={field.value || []}
                        onChange={field.onChange}
                        placeholder={t('Add tags...')}
                      />
                    </FormControl>
                    <FormDescription>
                      {t('Press Enter or comma to add tags')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SideDrawerSection>

            {/* Matching Configuration */}
            <SideDrawerSection>
              <h3 className='text-sm font-semibold'>{t('Matching Rules')}</h3>

              <FormField
                control={form.control}
                name='name_rule'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Name Rule')}</FormLabel>
                    <FormControl>
                      <RadioGroup
                        onValueChange={(value) =>
                          field.onChange(parseInt(value))
                        }
                        value={String(field.value)}
                        className='grid grid-cols-2 gap-4'
                      >
                        {getNameRuleOptions(t).map((option) => (
                          <div
                            key={option.value}
                            className='flex items-center space-x-2'
                          >
                            <RadioGroupItem
                              value={String(option.value)}
                              id={`rule-${option.value}`}
                            />
                            <Label
                              htmlFor={`rule-${option.value}`}
                              className='cursor-pointer font-normal'
                            >
                              {option.label}
                            </Label>
                          </div>
                        ))}
                      </RadioGroup>
                    </FormControl>
                    <FormDescription>
                      {t('How this model name should match requests')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SideDrawerSection>

            {/* Endpoints Configuration */}
            <SideDrawerSection>
              <div className='flex items-center justify-between'>
                <h3 className='text-sm font-semibold'>{t('Endpoints')}</h3>
                <Select<string>
                  items={[
                    ...Object.keys(ENDPOINT_TEMPLATES).map((key) => ({
                      value: key,
                      label: key,
                    })),
                  ]}
                  onValueChange={(v) =>
                    v !== null && handleFillEndpointTemplate(v)
                  }
                >
                  <SelectTrigger size='sm' className='w-[200px]'>
                    <SelectValue placeholder={t('Load template...')} />
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      {Object.keys(ENDPOINT_TEMPLATES).map((key) => (
                        <SelectItem key={key} value={key}>
                          {key}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </div>

              <FormField
                control={form.control}
                name='endpoints'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Endpoint Configuration')}</FormLabel>
                    <FormControl>
                      <JsonEditor
                        value={field.value || ''}
                        onChange={field.onChange}
                        keyPlaceholder='endpoint_type'
                        valuePlaceholder='{"path": "/v1/...", "method": "POST"}'
                        keyLabel='Endpoint Type'
                        valueLabel='Configuration'
                        valueType='any'
                        emptyMessage={t(
                          'No endpoints configured. Switch to JSON mode or add rows to define endpoints.'
                        )}
                      />
                    </FormControl>
                    <FormDescription>
                      {t('Define API endpoints for this model (JSON format)')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SideDrawerSection>
          </>
        )}
        {props.prices && (
          <SideDrawerSection>
            <h3 className='text-sm font-medium'>{t('Model pricing')}</h3>
            <RadioGroup
              value={pricingMode}
              onValueChange={(v) =>
                form.setValue('pricingMode', v as PricingMode, {
                  shouldDirty: true,
                })
              }
              className='flex gap-5'
            >
              <Label>
                <RadioGroupItem value='per-token' />
                {t('Per-token')}
              </Label>
              <Label>
                <RadioGroupItem value='per-request' />
                {t('Per-request')}
              </Label>
            </RadioGroup>
            {pricingMode === 'per-request' ? (
              <FormField
                control={form.control}
                name='price'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Fixed price')} · USD</FormLabel>
                    <FormControl>
                      <Input {...field} type='number' step='any' min='0' />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            ) : (
              <div className='grid grid-cols-2 gap-3'>
                {(Object.keys(priceFields) as PriceField[]).map((k) => (
                  <FormField
                    key={k}
                    control={form.control}
                    name={`pricing.${priceFields[k]}`}
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t(priceLabels[k])} · USD / 1M</FormLabel>
                        <FormControl>
                          <Input
                            {...field}
                            value={field.value ?? ''}
                            type='number'
                            min='0'
                            step='any'
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                ))}
              </div>
            )}
          </SideDrawerSection>
        )}

        {!pricingOnly && (
          <>
            {/* Status & Sync */}
            <SideDrawerSection>
              <h3 className='text-sm font-semibold'>{t('Status & Sync')}</h3>

              <FormField
                control={form.control}
                name='status'
                render={({ field }) => (
                  <FormItem className={sideDrawerSwitchItemClassName()}>
                    <div className='flex flex-col gap-0.5'>
                      <FormLabel className='text-base'>
                        {t('Enabled')}
                      </FormLabel>
                      <FormDescription>
                        {t('Enable or disable this model')}
                      </FormDescription>
                    </div>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='sync_official'
                render={({ field }) => (
                  <FormItem className={sideDrawerSwitchItemClassName()}>
                    <div className='flex flex-col gap-0.5'>
                      <FormLabel className='text-base'>
                        {t('Official Sync')}
                      </FormLabel>
                      <FormDescription>
                        {t('Sync this model with official upstream')}
                      </FormDescription>
                    </div>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </FormItem>
                )}
              />
            </SideDrawerSection>
          </>
        )}
      </form>
    </Form>
  )
}
