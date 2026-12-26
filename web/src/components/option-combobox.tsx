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
import { useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { matchesOption } from '@/lib/select-options'
import { cn } from '@/lib/utils'
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from '@/components/ui/combobox'
import { InputGroupAddon } from '@/components/ui/input-group'

interface Option {
  value: string
  label: string
  icon?: ReactNode
}

interface OptionComboboxProps {
  options: Option[]
  value: string
  onValueChange: (value: string) => void
  placeholder?: string
  searchPlaceholder?: string
  emptyText?: string
  allowCustomValue?: boolean
  className?: string
  id?: string
  'aria-describedby'?: string
  'aria-invalid'?: boolean
}

// Keep the search query separate from the submitted value. Only free-form
// fields commit keystrokes; Base UI also emits input changes on dismissal.
export function OptionCombobox(props: OptionComboboxProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<string | null>(null)
  const options = useMemo(
    () => new Map(props.options.map((option) => [option.value, option])),
    [props.options]
  )
  const selected = options.get(props.value)
  const label = selected?.label ?? props.value
  const placeholder = props.searchPlaceholder ?? props.placeholder
  return (
    <Combobox
      items={props.options}
      value={selected ?? null}
      isItemEqualToValue={(a, b) => a.value === b.value}
      itemToStringLabel={(option) => option.label}
      itemToStringValue={(option) => option.value}
      filter={(option, query) =>
        matchesOption(option.value, option.label, query)
      }
      inputValue={draft ?? label}
      onInputValueChange={(text, event) => {
        if (event.reason !== 'input-change') return
        setDraft(text)
        if (props.allowCustomValue) props.onValueChange(text)
      }}
      onOpenChange={(open) => {
        if (!open) setDraft(null)
      }}
      onValueChange={(option) => {
        if (option) {
          props.onValueChange(option.value)
          setDraft(null)
        }
      }}
    >
      <ComboboxInput
        id={props.id}
        aria-label={props.id ? undefined : placeholder}
        aria-invalid={props['aria-invalid']}
        aria-describedby={props['aria-describedby']}
        placeholder={placeholder}
        className={cn('w-full', props.className)}
        onFocus={(event) => event.currentTarget.select()}
        onBlur={() => setDraft(null)}
        onKeyDown={(event) => {
          if (
            event.key === 'Enter' &&
            !event.nativeEvent.isComposing &&
            event.currentTarget.getAttribute('aria-expanded') === 'true'
          ) {
            // Let the listbox finish the choice without submitting its parent form.
            event.preventDefault()
          }
        }}
      >
        {selected?.icon && (
          <InputGroupAddon aria-hidden='true'>{selected.icon}</InputGroupAddon>
        )}
      </ComboboxInput>
      <ComboboxContent>
        <ComboboxEmpty>
          {props.emptyText ?? t('No matching items')}
        </ComboboxEmpty>
        <ComboboxList>
          {(option: Option) => (
            <ComboboxItem key={option.value} value={option}>
              {option.icon}
              <span className='truncate'>{option.label}</span>
            </ComboboxItem>
          )}
        </ComboboxList>
      </ComboboxContent>
    </Combobox>
  )
}
