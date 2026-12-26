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
import { type ComponentProps, type ReactNode } from 'react'
import { Search, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
} from '@/components/ui/input-group'

type SearchInputProps = Omit<ComponentProps<'input'>, 'type' | 'children'> & {
  onClear?: () => void
  clearLabel?: string
  trailing?: ReactNode
}

export function SearchInput({
  className,
  onClear,
  clearLabel,
  trailing,
  ...input
}: SearchInputProps) {
  const { t } = useTranslation()
  const canClear = onClear && !!input.value
  return (
    <InputGroup className={className}>
      <InputGroupInput
        type='search'
        aria-label={input.placeholder ?? t('Search')}
        {...input}
        className={cn(
          'h-full',
          onClear && '[&::-webkit-search-cancel-button]:hidden'
        )}
      />
      <InputGroupAddon aria-hidden='true'>
        <Search />
      </InputGroupAddon>
      {(canClear || trailing) && (
        <InputGroupAddon align='inline-end'>
          {canClear ? (
            <InputGroupButton
              size='icon-xs'
              aria-label={clearLabel ?? t('Clear search')}
              disabled={input.disabled}
              onClick={onClear}
            >
              <X />
            </InputGroupButton>
          ) : (
            trailing
          )}
        </InputGroupAddon>
      )}
    </InputGroup>
  )
}
