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
import React, { useState, useMemo } from 'react'
import { ChevronsUpDown, CpuIcon, LayersIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useIsMobile } from '@/hooks/use-mobile'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import {
  Drawer,
  DrawerContent,
  DrawerHeader,
  DrawerTitle,
  DrawerTrigger,
} from '@/components/ui/drawer'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'

interface ModelOption {
  label: string
  value: string
  category?: string
  description?: string
}

interface GroupOption {
  label: string
  value: string
  ratio?: number | string
  desc?: string
  description?: string
}

interface ModelSelectorProps {
  selectedModel: string
  models: ModelOption[]
  onModelChange: (value: string) => void
  className?: string
  disabled?: boolean
}

interface GroupSelectorProps {
  selectedGroup: string
  groups: GroupOption[]
  onGroupChange: (value: string) => void
  className?: string
  disabled?: boolean
}

function GroupRatio(props: { ratio?: number | string }) {
  const { t } = useTranslation()
  if (props.ratio === undefined || props.ratio === '') return null
  let label = props.ratio
  if (typeof props.ratio === 'number') label = `${props.ratio}×`
  if (props.ratio === '自动') label = t('Auto')
  return (
    <Badge
      variant='secondary'
      aria-label={t('Ratio: {{value}}', { value: label })}
    >
      {label}
    </Badge>
  )
}

type Choice = ModelOption & GroupOption

interface PickerProps {
  title: string
  placeholder: string
  emptyLabel: string
  sections: { heading: string; options: Choice[] }[]
  selected: string
  onChange: (value: string) => void
  trigger: React.ReactElement
  disabled?: boolean
}

function OptionPicker(props: PickerProps) {
  const [open, setOpen] = useState(false)
  const isMobile = useIsMobile()

  const content = (
    <Command
      label={props.title}
      filter={(value, search, keywords) => {
        const query = search.trim().toLowerCase()
        return [value, ...(keywords ?? [])].some((term) =>
          term.toLowerCase().includes(query)
        )
          ? 1
          : 0
      }}
    >
      <CommandInput
        placeholder={props.placeholder}
        aria-label={props.placeholder}
      />
      <CommandList
        className={isMobile ? 'max-h-[55dvh] pb-4' : 'max-h-[300px]'}
      >
        <CommandEmpty>{props.emptyLabel}</CommandEmpty>
        {props.sections.map((section) => (
          <CommandGroup key={section.heading} heading={section.heading}>
            {section.options.map((item) => {
              const description = item.desc || item.description
              return (
                <CommandItem
                  key={item.value}
                  value={item.value}
                  keywords={[item.label, description ?? '']}
                  data-checked={props.selected === item.value}
                  disabled={props.disabled}
                  onSelect={() => {
                    props.onChange(item.value)
                    setOpen(false)
                  }}
                  className='min-h-11 sm:min-h-8 sm:text-xs'
                >
                  <div className='flex min-w-0 flex-1 flex-col gap-0.5'>
                    <span className='truncate font-medium'>{item.label}</span>
                    {description && (
                      <span className='text-muted-foreground text-xs wrap-anywhere'>
                        {description}
                      </span>
                    )}
                  </div>
                  <GroupRatio ratio={item.ratio} />
                </CommandItem>
              )
            })}
          </CommandGroup>
        ))}
      </CommandList>
    </Command>
  )
  if (isMobile) {
    return (
      <Drawer open={open} onOpenChange={setOpen}>
        <DrawerTrigger asChild>{props.trigger}</DrawerTrigger>
        <DrawerContent aria-describedby={undefined}>
          <DrawerHeader>
            <DrawerTitle>{props.title}</DrawerTitle>
          </DrawerHeader>
          {content}
        </DrawerContent>
      </Drawer>
    )
  }
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger render={props.trigger} />
      <PopoverContent
        className='w-[min(90vw,20rem)] p-0'
        align='start'
        collisionPadding={8}
      >
        {content}
      </PopoverContent>
    </Popover>
  )
}

export const ModelSelector = React.memo(function ModelSelector(
  props: ModelSelectorProps
) {
  const { t } = useTranslation()
  const current = props.models.find(
    (model) => model.value === props.selectedModel
  )
  const sections = useMemo(() => {
    const groups = new Map<string, ModelOption[]>()
    for (const model of props.models) {
      const category = model.category || t('Other')
      const options = groups.get(category)
      if (options) options.push(model)
      else groups.set(category, [model])
    }
    return Array.from(groups, ([category, options]) => ({
      heading: t('{{category}} Models', { category }),
      options,
    }))
  }, [props.models, t])
  const label = current?.label || t('Model')
  return (
    <OptionPicker
      sections={sections}
      title={t('Select Model')}
      placeholder={t('Search models...')}
      emptyLabel={t('No model found.')}
      selected={props.selectedModel}
      onChange={props.onModelChange}
      disabled={props.disabled}
      trigger={
        <Button
          type='button'
          size='sm'
          variant='outline'
          aria-label={label}
          disabled={props.disabled}
          className={cn(
            'size-8 gap-2 p-0 shadow-none sm:w-auto sm:px-3',
            props.className
          )}
        >
          <CpuIcon className='text-muted-foreground size-4 sm:hidden' />
          <span className='hidden truncate text-xs sm:block'>{label}</span>
          <ChevronsUpDown className='text-muted-foreground hidden size-4 opacity-50 sm:block' />
        </Button>
      }
    />
  )
})

export const GroupSelector = React.memo(function GroupSelector(
  props: GroupSelectorProps
) {
  const { t } = useTranslation()
  const current = props.groups.find(
    (group) => group.value === props.selectedGroup
  )
  return (
    <OptionPicker
      sections={[{ heading: t('Model Group'), options: props.groups }]}
      title={t('Choose Group')}
      placeholder={t('Search groups...')}
      emptyLabel={t('No group found.')}
      selected={props.selectedGroup}
      onChange={props.onGroupChange}
      disabled={props.disabled}
      trigger={
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={props.disabled}
          className={cn('h-8 gap-2 px-2 shadow-none sm:px-3', props.className)}
        >
          <LayersIcon className='text-muted-foreground size-4 sm:hidden' />
          <span className='max-w-24 truncate sm:max-w-40'>
            {current?.label || t('Group')}
          </span>
          <GroupRatio ratio={current?.ratio} />
          <ChevronsUpDown className='text-muted-foreground hidden size-4 opacity-50 sm:block' />
        </Button>
      }
    />
  )
})

export interface ModelGroupSelectorProps {
  // Model props
  selectedModel: string
  models: ModelOption[]
  onModelChange: (value: string) => void
  // Group props
  selectedGroup: string
  groups: GroupOption[]
  onGroupChange: (value: string) => void
  // Common props
  className?: string
  disabled?: boolean
  modelDisabled?: boolean
  groupDisabled?: boolean
}

/**
 * Combined Model and Group Selector Component
 * Provides both model and group selection in a unified interface
 */
export const ModelGroupSelector: React.FC<ModelGroupSelectorProps> = ({
  selectedModel,
  models,
  onModelChange,
  selectedGroup,
  groups,
  onGroupChange,
  className,
  disabled = false,
  modelDisabled = false,
  groupDisabled = false,
}) => {
  return (
    <div className={cn('flex items-center gap-2', className)}>
      <GroupSelector
        selectedGroup={selectedGroup}
        groups={groups}
        onGroupChange={onGroupChange}
        disabled={disabled || groupDisabled}
      />
      <ModelSelector
        selectedModel={selectedModel}
        models={models}
        onModelChange={onModelChange}
        disabled={disabled || modelDisabled}
      />
    </div>
  )
}
