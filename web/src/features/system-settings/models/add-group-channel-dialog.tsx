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
import { Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { GroupChannelOption } from '../types'

type Props = {
  available: GroupChannelOption[]
  disabled: boolean
  onAdd: (channel: GroupChannelOption) => void
}

export function AddGroupChannelDialog(props: Props) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const search = query.trim().toLowerCase()
  const matches = open
    ? props.available.filter(
        (channel) =>
          `#${channel.id} ${channel.name}`.toLowerCase().includes(search) ||
          channel.models.some((model) => model.toLowerCase().includes(search))
      )
    : []

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (next) setQuery('')
      }}
    >
      <DialogTrigger
        disabled={props.disabled}
        render={<Button type='button' variant='outline' size='sm' />}
      >
        <Plus />
        {t('groupChannels.add')}
      </DialogTrigger>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('groupChannels.add')}</DialogTitle>
        </DialogHeader>
        <Input
          type='search'
          value={query}
          aria-label={t('groupChannels.search')}
          placeholder={t('groupChannels.search')}
          onChange={(event) => setQuery(event.target.value)}
        />
        <ul className='max-h-[50dvh] min-w-0 divide-y overflow-y-auto overscroll-contain rounded-lg border'>
          {matches.length === 0 && (
            <li className='text-muted-foreground p-5 text-center text-sm'>
              {t('No channels found')}
            </li>
          )}
          {matches.map((channel) => (
            <li key={channel.id}>
              <button
                type='button'
                className='hover:bg-muted focus-visible:bg-muted flex min-h-11 w-full cursor-pointer items-center gap-2 px-3 py-2 text-left'
                disabled={props.disabled}
                onClick={() => {
                  props.onAdd(channel)
                  setOpen(false)
                }}
              >
                <span className='text-muted-foreground text-xs tabular-nums'>
                  #{channel.id}
                </span>
                <span
                  className='min-w-0 flex-1 truncate font-medium'
                  title={channel.name}
                >
                  {channel.name || t('Unnamed channel')}
                </span>
                <Plus className='size-4' aria-hidden />
                <span className='sr-only'>{t('Add')}</span>
              </button>
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  )
}
