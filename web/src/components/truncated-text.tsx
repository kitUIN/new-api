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
import { cn } from '@/lib/utils'
import { useTextOverflow } from '@/hooks/use-text-overflow'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'

interface TruncatedTextProps {
  text: string
  className?: string
  maxWidth?: string
  side?: 'top' | 'bottom' | 'left' | 'right'
}

export function TruncatedText(props: TruncatedTextProps) {
  const { ref, overflowing } = useTextOverflow(props.text)
  return (
    <span
      ref={ref}
      className={cn(
        'has-focus-visible:ring-ring block min-w-0 truncate has-focus-visible:ring-2',
        props.maxWidth ?? 'max-w-[200px]',
        props.className
      )}
    >
      {overflowing ? (
        <Popover>
          <PopoverTrigger
            nativeButton={false}
            render={<span className='cursor-help outline-none' />}
            openOnHover
            onClick={(event) => event.stopPropagation()}
          >
            {props.text}
          </PopoverTrigger>
          <PopoverContent
            side={props.side ?? 'top'}
            className='w-fit max-w-xs text-xs break-all'
          >
            {props.text}
          </PopoverContent>
        </Popover>
      ) : (
        props.text
      )}
    </span>
  )
}
