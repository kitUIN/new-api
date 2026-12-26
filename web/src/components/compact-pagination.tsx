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
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'

type CompactPaginationProps = {
  page: number
  pageCount: number
  onPageChange: (page: number) => void
  disabled?: boolean
  className?: string
  label?: string
}

/** Controlled, one-based pagination for compact lists and dialogs. */
export function CompactPagination(props: CompactPaginationProps) {
  const { t } = useTranslation()
  return (
    <div
      className={cn(
        'flex items-center gap-2 text-xs tabular-nums',
        props.className
      )}
    >
      <Button
        type='button'
        variant='outline'
        size='icon'
        disabled={props.disabled || props.page <= 1}
        aria-label={t('Previous page')}
        onClick={() => props.onPageChange(props.page - 1)}
      >
        <ChevronLeft className='rtl:rotate-180' />
      </Button>
      <span className='min-w-10 text-center' aria-live='polite'>
        {props.label ?? `${props.page} / ${props.pageCount}`}
      </span>
      <Button
        type='button'
        variant='outline'
        size='icon'
        disabled={props.disabled || props.page >= props.pageCount}
        aria-label={t('Next page')}
        onClick={() => props.onPageChange(props.page + 1)}
      >
        <ChevronRight className='rtl:rotate-180' />
      </Button>
    </div>
  )
}
