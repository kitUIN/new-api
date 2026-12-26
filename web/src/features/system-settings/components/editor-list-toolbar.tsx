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
import type { ReactNode } from 'react'
import { Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { SearchInput } from '@/components/search-input'

interface EditorListToolbarProps {
  search: string
  onSearch: (text: string) => void
  placeholder: string
  addLabel: string
  onAdd: () => void
  actions?: ReactNode
}

export function EditorListToolbar(props: EditorListToolbarProps) {
  return (
    <div className='flex flex-col gap-3 sm:flex-row sm:items-center'>
      <SearchInput
        className='sm:flex-1'
        placeholder={props.placeholder}
        value={props.search}
        onChange={(event) => props.onSearch(event.target.value)}
      />
      <div className='flex gap-2'>
        {props.actions}
        <Button
          type='button'
          onClick={(event) => {
            event.stopPropagation()
            props.onAdd()
          }}
          className='flex-1 sm:flex-none'
        >
          <Plus data-icon='inline-start' />
          {props.addLabel}
        </Button>
      </div>
    </div>
  )
}

export function EditorListEmpty(props: { children: ReactNode }) {
  return (
    <div
      className='text-muted-foreground rounded-lg border border-dashed p-8 text-center text-sm'
      role='status'
    >
      {props.children}
    </div>
  )
}
