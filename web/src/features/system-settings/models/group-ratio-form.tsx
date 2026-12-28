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
import { memo, useCallback, useState } from 'react'
import { type UseFormReturn } from 'react-hook-form'
import { useQuery } from '@tanstack/react-query'
import { Code2, Eye, HelpCircle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { getRuleAutoGroupLabel } from '@/lib/rule-auto-groups'
import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from '@/components/ui/accordion'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import {
  sideDrawerContentClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { getGroups, type RuleAutoGroupInfo } from '@/features/users/api'
import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageActionsPortal } from '../components/settings-page-context'
import { GroupDrawingResolutionsEditor } from './group-drawing-resolutions-editor'
import { GroupOpeningHoursEditor } from './group-opening-hours-editor'
import { GroupRatioVisualEditor } from './group-ratio-visual-editor'
import { GroupSpecialUsableRulesEditor } from './group-special-usable-editor'
import { RoutePreviewDialog } from './route-preview-dialog'
import { useGroupChannelEdits } from './use-group-channel-edits'

type GroupFormValues = {
  GroupRatio: string
  TopupGroupRatio: string
  UserUsableGroups: string
  GroupGroupRatio: string
  GroupTypes: string
  CCSwitchBindings: string
  SubscriptionModelRatios: string
  GroupTimedRatios: string
  GroupDrawingResolutions: string
  GroupOpeningHours: string
  GroupCombinations: string
  AutoGroups: string
  AutoGroupOrderType: 'priority' | 'ratio_asc'
  DefaultUseAutoGroup: boolean
  RuleAutoGroupsEnabled: boolean
  GroupOverflowAtCapacityEnabled: boolean
  SessionRerouteOnTokenGroupChangeEnabled: boolean
  GroupSpecialUsableGroup: string
  UpstreamGroupRatioBindings: string
}

type GroupRatioFormProps = {
  form: UseFormReturn<GroupFormValues>
  onSave: (values: GroupFormValues) => Promise<void>
  isSaving: boolean
}

export const GroupRatioForm = memo(function GroupRatioForm({
  form,
  onSave,
  isSaving: updatingOptions,
}: GroupRatioFormProps) {
  const { t } = useTranslation()
  const channels = useGroupChannelEdits(onSave)
  const isSaving = updatingOptions || channels.isSaving
  const saveLabel = channels.edits.size
    ? t('groupChannels.saveTogether')
    : t('Save group ratios')
  const [editMode, setEditMode] = useState<'visual' | 'json'>('visual')
  const [guideOpen, setGuideOpen] = useState(false)
  const rotateAtCapacity = form.watch('GroupOverflowAtCapacityEnabled')
  const ruleAutoGroupsEnabled = form.watch('RuleAutoGroupsEnabled')
  const { data: groupsResponse } = useQuery({
    queryKey: ['groups', 'rule-auto-groups'],
    queryFn: () => getGroups(),
    staleTime: 5 * 60 * 1000,
    enabled: ruleAutoGroupsEnabled,
  })

  const handleFieldChange = useCallback(
    (field: keyof GroupFormValues, value: string) => {
      form.setValue(field, value, {
        shouldValidate: true,
        shouldDirty: true,
      })
    },
    [form]
  )

  const toggleEditMode = useCallback(() => {
    setEditMode((prev) => (prev === 'visual' ? 'json' : 'visual'))
  }, [])

  return (
    <div className='space-y-6'>
      <div className='flex flex-wrap items-center justify-end gap-2'>
        <div className='mr-auto flex items-center gap-2'>
          <Switch
            id='rule-auto-groups-toggle'
            checked={ruleAutoGroupsEnabled}
            disabled={isSaving}
            onCheckedChange={(enabled) =>
              form.setValue('RuleAutoGroupsEnabled', enabled, {
                shouldDirty: true,
              })
            }
          />
          <Label htmlFor='rule-auto-groups-toggle'>
            {t('Rule-based auto groups')}
          </Label>
        </div>
        <RoutePreviewDialog />
        <Button variant='outline' size='sm' onClick={() => setGuideOpen(true)}>
          <HelpCircle className='mr-2 h-4 w-4' />
          {t('Usage guide')}
        </Button>
        <Button
          variant='outline'
          size='sm'
          onClick={toggleEditMode}
          disabled={isSaving}
        >
          {editMode === 'visual' ? (
            <>
              <Code2 className='mr-2 h-4 w-4' />
              {t('Switch to JSON')}
            </>
          ) : (
            <>
              <Eye className='mr-2 h-4 w-4' />
              {t('Switch to Visual')}
            </>
          )}
        </Button>
      </div>

      <GroupPricingGuide open={guideOpen} onOpenChange={setGuideOpen} />

      <p className='text-muted-foreground text-sm'>
        {t('groupPricing.ruleAutoGroupsHint')}
      </p>

      <div className='flex items-center justify-between gap-4 rounded-lg border p-4'>
        <div className='min-w-0 space-y-1'>
          <Label htmlFor='group-overflow-at-capacity'>
            {t('groupPricing.rotateAtCapacity')}
          </Label>
          <p id='group-overflow-help' className='text-muted-foreground text-sm'>
            {rotateAtCapacity
              ? t('groupPricing.rotateFirst')
              : t('groupPricing.queueFirst')}
          </p>
        </div>
        <Switch
          id='group-overflow-at-capacity'
          aria-describedby='group-overflow-help'
          checked={rotateAtCapacity}
          disabled={isSaving}
          onCheckedChange={(enabled) =>
            form.setValue('GroupOverflowAtCapacityEnabled', enabled, {
              shouldDirty: true,
            })
          }
        />
      </div>

      <div className='flex items-center justify-between gap-4 rounded-lg border p-4'>
        <div className='min-w-0 space-y-1'>
          <Label htmlFor='session-reroute-on-group-change'>
            {t('groupPricing.rerouteOnGroupChange')}
          </Label>
          <p
            id='session-reroute-help'
            className='text-muted-foreground text-sm'
          >
            {t('groupPricing.rerouteOnGroupChangeHint')}
          </p>
        </div>
        <Switch
          id='session-reroute-on-group-change'
          aria-describedby='session-reroute-help'
          checked={form.watch('SessionRerouteOnTokenGroupChangeEnabled')}
          disabled={isSaving}
          onCheckedChange={(enabled) =>
            form.setValue('SessionRerouteOnTokenGroupChangeEnabled', enabled, {
              shouldDirty: true,
            })
          }
        />
      </div>

      {ruleAutoGroupsEnabled && (
        <RuleAutoGroupsCard groups={groupsResponse?.auto_groups ?? []} />
      )}

      <Form {...form}>
        <SettingsPageActionsPortal>
          <Button
            type='button'
            size='sm'
            onClick={form.handleSubmit(channels.submit)}
            disabled={isSaving}
          >
            {isSaving ? t('Saving...') : saveLabel}
          </Button>
        </SettingsPageActionsPortal>
        {editMode === 'visual' ? (
          <fieldset className='min-w-0 space-y-6' disabled={isSaving}>
            <GroupRatioVisualEditor
              channelEditor={channels}
              subscriptionModelRatios={form.watch('SubscriptionModelRatios')}
              subscriptionRatiosError={
                form.formState.errors.SubscriptionModelRatios?.message
              }
              groupTimedRatios={form.watch('GroupTimedRatios')}
              timedRatiosError={form.formState.errors.GroupTimedRatios?.message}
              groupDrawingResolutions={form.watch('GroupDrawingResolutions')}
              groupOpeningHours={form.watch('GroupOpeningHours')}
              openingHoursError={
                form.formState.errors.GroupOpeningHours?.message
              }
              groupRatio={form.watch('GroupRatio')}
              topupGroupRatio={form.watch('TopupGroupRatio')}
              userUsableGroups={form.watch('UserUsableGroups')}
              groupGroupRatio={form.watch('GroupGroupRatio')}
              groupTypes={form.watch('GroupTypes')}
              ccSwitchBindings={form.watch('CCSwitchBindings')}
              groupCombinations={form.watch('GroupCombinations')}
              autoGroups={form.watch('AutoGroups')}
              upstreamGroupRatioBindings={form.watch(
                'UpstreamGroupRatioBindings'
              )}
              onChange={(field, value) =>
                handleFieldChange(field as keyof GroupFormValues, value)
              }
            />

            <GroupSpecialUsableRulesEditor
              value={form.watch('GroupSpecialUsableGroup')}
              onChange={(value) =>
                handleFieldChange('GroupSpecialUsableGroup', value)
              }
            />

            <AutoGroupOrderTypeField form={form} />

            <FormField
              control={form.control}
              name='DefaultUseAutoGroup'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>{t('Default to auto groups')}</FormLabel>
                    <FormDescription>
                      {t(
                        'When enabled, newly created tokens start in the first auto group.'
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
          </fieldset>
        ) : (
          <SettingsForm onSubmit={form.handleSubmit(channels.submit)}>
            <FormField
              control={form.control}
              name='CCSwitchBindings'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('CC Switch profiles')}</FormLabel>
                  <FormControl>
                    <Textarea {...field} className='min-h-24 font-mono' />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'Map group names to CC Switch profile IDs. Omit a group to use the default.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='SubscriptionModelRatios'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('subscriptionModelRatio.title')}</FormLabel>
                  <FormControl>
                    <Textarea
                      {...field}
                      rows={10}
                      onChange={(event) =>
                        handleFieldChange(
                          'SubscriptionModelRatios',
                          event.target.value
                        )
                      }
                    />
                  </FormControl>
                  <FormDescription>
                    {t('subscriptionModelRatio.help')}
                  </FormDescription>
                  {form.formState.errors.SubscriptionModelRatios && (
                    <p role='alert' className='text-destructive text-sm'>
                      {t('subscriptionModelRatio.invalid')}
                    </p>
                  )}
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='GroupTimedRatios'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('timedRatio.title')}</FormLabel>
                  <FormControl>
                    <Textarea
                      {...field}
                      rows={10}
                      onChange={(event) =>
                        handleFieldChange(
                          'GroupTimedRatios',
                          event.target.value
                        )
                      }
                    />
                  </FormControl>
                  <FormDescription>{t('timedRatio.help')}</FormDescription>
                  {form.formState.errors.GroupTimedRatios && (
                    <p role='alert' className='text-destructive text-sm'>
                      {t('timedRatio.invalid')}
                    </p>
                  )}
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='GroupDrawingResolutions'
              render={({ field }) => (
                <GroupDrawingResolutionsEditor
                  value={field.value}
                  onChange={field.onChange}
                />
              )}
            />
            <FormField
              control={form.control}
              name='GroupOpeningHours'
              render={({ field, fieldState }) => (
                <FormItem>
                  <GroupOpeningHoursEditor
                    value={field.value}
                    groups={form.watch('GroupRatio')}
                    onChange={(value) =>
                      handleFieldChange('GroupOpeningHours', value)
                    }
                  />
                  {fieldState.error && (
                    <p role='alert' className='text-destructive text-sm'>
                      {t(
                        'Invalid opening hours. Use HH:mm intervals with different start and end times.'
                      )}
                    </p>
                  )}
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='GroupRatio'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Group ratios')}</FormLabel>
                  <FormControl>
                    <Textarea rows={8} {...field} />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'JSON map of group → ratio applied when the user selects the group explicitly.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='TopupGroupRatio'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Top-up group ratios')}</FormLabel>
                  <FormControl>
                    <Textarea rows={6} {...field} />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'Optional multiplier per user group used when calculating recharge pricing. Provide a JSON object such as'
                    )}
                    {` { "default": 1, "vip": 1.2 }`}.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='UserUsableGroups'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Selectable groups')}</FormLabel>
                  <FormControl>
                    <Textarea rows={6} {...field} />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'JSON map of group → description exposed when users create API keys.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='GroupGroupRatio'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Inter-group overrides')}</FormLabel>
                  <FormControl>
                    <Textarea rows={8} {...field} />
                  </FormControl>
                  <FormDescription>
                    {t('Nested JSON: source group →')}{' '}
                    {`{ targetGroup: ratio }`}{' '}
                    {t(
                      'to override billing when a user in one group uses a token of another group.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='AutoGroups'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Auto assignment order')}</FormLabel>
                  <FormControl>
                    <Textarea rows={6} {...field} />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'JSON array of group identifiers. When enabled below, new tokens rotate through this list.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='GroupCombinations'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Group combinations')}</FormLabel>
                  <FormControl>
                    <Textarea rows={8} {...field} />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'JSON map of combination groups to ordered member groups and selected models.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='GroupSpecialUsableGroup'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Special usable group rules')}</FormLabel>
                  <FormControl>
                    <Textarea rows={8} {...field} />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'Nested JSON defining per-group rules for adding (+:), removing (-:), or appending usable groups.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='UpstreamGroupRatioBindings'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Upstream group ratio bindings')}</FormLabel>
                  <FormControl>
                    <Textarea rows={8} {...field} />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'JSON map defining upstream-controlled group ratios and offsets.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <AutoGroupOrderTypeField form={form} />

            <FormField
              control={form.control}
              name='DefaultUseAutoGroup'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>{t('Default to auto groups')}</FormLabel>
                    <FormDescription>
                      {t(
                        'When enabled, newly created tokens start in the first auto group.'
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
          </SettingsForm>
        )}
      </Form>
    </div>
  )
})

function RuleAutoGroupsCard(props: { groups: RuleAutoGroupInfo[] }) {
  const { t } = useTranslation()

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Rule-based auto groups')}</CardTitle>
        <CardDescription>
          {t(
            'These groups select matching concrete groups by effective ratio and apply per-session circuit breaking.'
          )}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <div className='grid gap-3 md:grid-cols-2'>
          {props.groups.map((group) => (
            <div key={group.name} className='space-y-2 rounded-md border p-3'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <span className='font-medium'>
                  {getRuleAutoGroupLabel(group.name, group.label, t)}
                </span>
                {group.ratio_range && (
                  <Badge variant='outline'>{group.ratio_range.display}</Badge>
                )}
              </div>
              <p className='text-muted-foreground text-sm'>
                {group.description}
              </p>
              <div className='flex flex-wrap gap-1.5'>
                {group.matched_groups.length > 0 ? (
                  group.matched_groups.map((matchedGroup) => (
                    <Badge key={matchedGroup} variant='secondary'>
                      {matchedGroup}
                    </Badge>
                  ))
                ) : (
                  <span className='text-muted-foreground text-xs'>
                    {t('No matching groups')}
                  </span>
                )}
              </div>
            </div>
          ))}
        </div>
      </CardContent>
    </Card>
  )
}

function AutoGroupOrderTypeField(props: {
  form: UseFormReturn<GroupFormValues>
}) {
  const { t } = useTranslation()

  return (
    <FormField
      control={props.form.control}
      name='AutoGroupOrderType'
      render={({ field }) => (
        <FormItem>
          <FormLabel>{t('Auto group order type')}</FormLabel>
          <Select
            items={[
              { value: 'priority', label: t('Priority order') },
              { value: 'ratio_asc', label: t('Ratio ascending') },
            ]}
            value={field.value}
            onValueChange={field.onChange}
          >
            <FormControl>
              <SelectTrigger>
                <SelectValue placeholder={t('Select order type')} />
              </SelectTrigger>
            </FormControl>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                <SelectItem value='priority'>{t('Priority order')}</SelectItem>
                <SelectItem value='ratio_asc'>
                  {t('Ratio ascending')}
                </SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
          <FormDescription>
            {t(
              'Priority order uses the configured list order. Ratio ascending automatically tries lower effective group ratios first.'
            )}
          </FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

type GroupPricingGuideProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
}

function GuideCodeBlock({ children }: { children: string }) {
  return (
    <pre className='bg-muted/60 overflow-x-auto rounded-lg border px-3 py-2 text-xs leading-6 whitespace-pre-wrap'>
      {children}
    </pre>
  )
}

function GroupPricingGuide({ open, onOpenChange }: GroupPricingGuideProps) {
  const { t } = useTranslation()

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side='right'
        className={sideDrawerContentClassName('sm:max-w-2xl')}
      >
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle>{t('Group pricing usage guide')}</SheetTitle>
          <SheetDescription>
            {t(
              'Understand how user groups, token groups, ratios, and special rules work together.'
            )}
          </SheetDescription>
        </SheetHeader>

        <div className={sideDrawerFormClassName('gap-5')}>
          <section className='space-y-2'>
            <h3 className='text-sm font-semibold'>{t('Core concepts')}</h3>
            <div className='text-muted-foreground space-y-2 text-sm leading-6'>
              <p>
                <span className='text-foreground font-medium'>
                  {t('User group')}
                </span>
                {': '}
                {t(
                  'Assigned by administrators and used to represent a user level, such as default or vip.'
                )}
              </p>
              <p>
                <span className='text-foreground font-medium'>
                  {t('Token group')}
                </span>
                {': '}
                {t(
                  'Selected when creating a token and used as the default billing group for API calls.'
                )}
              </p>
              <p>
                <span className='text-foreground font-medium'>
                  {t('Ratio')}
                </span>
                {': '}
                {t(
                  'A billing multiplier. Lower ratios mean lower API call costs.'
                )}
              </p>
              <p>
                <span className='text-foreground font-medium'>
                  {t('User selectable')}
                </span>
                {': '}
                {t(
                  'When enabled, users can pick this group when creating tokens.'
                )}
              </p>
            </div>
          </section>

          <Accordion className='rounded-lg border px-3'>
            <AccordionItem value='groups'>
              <AccordionTrigger>{t('Pricing group example')}</AccordionTrigger>
              <AccordionContent className='space-y-3'>
                <p className='text-muted-foreground text-sm leading-6'>
                  {t(
                    'Use the pricing group table to manage the ratio and whether the group appears in the token creation dropdown.'
                  )}
                </p>
                <GuideCodeBlock>
                  {`${t('Group name')}   ${t('Ratio')}   ${t('User selectable')}   ${t('Description')}
standard     1.0     ${t('Yes')}               ${t('Standard price')}
premium      0.5     ${t('Yes')}               ${t('Premium plan, half price')}
vip          0.5     ${t('No')}                ${t('Assigned by administrator only')}`}
                </GuideCodeBlock>
                <p className='text-muted-foreground text-sm leading-6'>
                  {t(
                    'Users only see groups marked as user selectable. Non-selectable groups can still be assigned by administrators.'
                  )}
                </p>
              </AccordionContent>
            </AccordionItem>

            <AccordionItem value='auto'>
              <AccordionTrigger>{t('Auto group behavior')}</AccordionTrigger>
              <AccordionContent className='space-y-3'>
                <p className='text-muted-foreground text-sm leading-6'>
                  {t(
                    'When a token uses the auto group, the system tries groups from top to bottom until it finds an available group.'
                  )}
                </p>
                <GuideCodeBlock>{`["default", "vip"]`}</GuideCodeBlock>
                <p className='text-muted-foreground text-sm leading-6'>
                  {t(
                    'If default auto group is enabled, newly created tokens start with auto instead of an empty group.'
                  )}
                </p>
              </AccordionContent>
            </AccordionItem>

            <AccordionItem value='special-ratio'>
              <AccordionTrigger>{t('Special ratio rules')}</AccordionTrigger>
              <AccordionContent className='space-y-3'>
                <p className='text-muted-foreground text-sm leading-6'>
                  {t(
                    'Special ratios override the token group ratio for specific user group and token group combinations.'
                  )}
                </p>
                <GuideCodeBlock>{`{
  "vip": {
    "standard": 0.8,
    "premium": 0.3
  }
}`}</GuideCodeBlock>
                <p className='text-muted-foreground text-sm leading-6'>
                  {t(
                    'Only configured combinations are overridden. All other calls keep the token group base ratio.'
                  )}
                </p>
              </AccordionContent>
            </AccordionItem>

            <AccordionItem value='usable'>
              <AccordionTrigger>
                {t('Special usable group rules')}
              </AccordionTrigger>
              <AccordionContent className='space-y-3'>
                <p className='text-muted-foreground text-sm leading-6'>
                  {t(
                    'Special usable group rules can add, remove, or append selectable token groups for a specific user group.'
                  )}
                </p>
                <GuideCodeBlock>{`{
  "vip": {
    "+:premium": "${t('Premium plan, half price')}",
    "-:default": "remove",
    "special": "${t('Special group')}"
  }
}`}</GuideCodeBlock>
                <p className='text-muted-foreground text-sm leading-6'>
                  {t(
                    'Use +: to add a group, -: to remove a default selectable group, or no prefix to append a group.'
                  )}
                </p>
              </AccordionContent>
            </AccordionItem>
          </Accordion>
        </div>
      </SheetContent>
    </Sheet>
  )
}
