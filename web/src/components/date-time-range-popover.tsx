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
import { useState, type ReactElement, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import dayjs from '@/lib/dayjs'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'

export type DateTimeRange = { start?: Date; end?: Date }

interface DateTimeRangePopoverProps extends DateTimeRange {
  trigger: ReactElement
  onChange: (range: DateTimeRange) => void
  requireOrderedRange?: boolean
  presets?: (apply: (range: DateTimeRange) => void) => ReactNode
}

function toInputValue(date?: Date): string {
  return date ? dayjs(date).format('YYYY-MM-DDTHH:mm') : ''
}

function fromInputValue(value: string): Date | undefined {
  if (!value) return undefined
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? undefined : date
}

export function DateTimeRangePopover(props: DateTimeRangePopoverProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [draftStart, setDraftStart] = useState('')
  const [draftEnd, setDraftEnd] = useState('')
  const start = fromInputValue(draftStart)
  const end = fromInputValue(draftEnd)
  const canApply = !props.requireOrderedRange || (start && end && start < end)

  const handleOpenChange = (nextOpen: boolean) => {
    if (nextOpen) {
      setDraftStart(toInputValue(props.start))
      setDraftEnd(toInputValue(props.end))
    }
    setOpen(nextOpen)
  }
  const apply = (range: DateTimeRange) => {
    props.onChange(range)
    setOpen(false)
  }
  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger render={props.trigger} />
      <PopoverContent
        align='start'
        className='w-[min(520px,calc(100vw-2rem))] p-3'
      >
        <div className='space-y-3'>
          <div className='grid gap-2 sm:grid-cols-[1fr_auto_1fr] sm:items-end'>
            <label className='block space-y-1.5'>
              <span className='text-muted-foreground block text-xs'>
                {t('Start Time')}
              </span>
              <Input
                type='datetime-local'
                value={draftStart}
                onChange={(event) => setDraftStart(event.target.value)}
                className='h-8 text-sm leading-5 tabular-nums'
              />
            </label>
            <span
              className='text-muted-foreground hidden pb-2 text-xs sm:block'
              aria-hidden='true'
            >
              ~
            </span>
            <label className='block space-y-1.5'>
              <span className='text-muted-foreground block text-xs'>
                {t('End Time')}
              </span>
              <Input
                type='datetime-local'
                value={draftEnd}
                onChange={(event) => setDraftEnd(event.target.value)}
                className='h-8 text-sm leading-5 tabular-nums'
              />
            </label>
          </div>
          {props.presets?.(apply)}
          <div className='flex justify-end'>
            <Button
              type='button'
              size='sm'
              className='h-8'
              disabled={!canApply}
              onClick={() => apply({ start, end })}
            >
              {t('Confirm')}
            </Button>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  )
}
