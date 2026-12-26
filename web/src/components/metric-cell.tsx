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
import type { LucideIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Skeleton } from '@/components/ui/skeleton'

const metricStyles = {
  default: {
    container: 'bg-muted/40 gap-1.5 rounded-xl px-3 py-2.5',
    label: 'text-[11px]',
    value: 'text-sm',
  },
  compact: {
    container: 'bg-metric-tile gap-1 rounded-md px-2.5 py-2',
    label: 'text-[10px]',
    value: 'text-xs',
  },
  outlined: {
    container: 'bg-background gap-1 rounded-lg border p-3',
    label: 'text-[10px] tracking-wider uppercase',
    value: 'text-base @2xl/details:text-lg',
  },
  inline: {
    container: 'flex-row items-center gap-1.5',
    label: 'text-[11px]',
    value: 'text-xs',
  },
}

type MetricCellProps = {
  icon: LucideIcon
  label: string
  value: string
  title?: string
  loading?: boolean
  valueClassName?: string
  variant?: keyof typeof metricStyles
}

export function MetricCell(props: MetricCellProps) {
  const style = metricStyles[props.variant ?? 'default']
  return (
    <div
      className={cn('flex min-w-0 flex-col', style.container)}
      title={props.title}
    >
      <span
        className={cn(
          'text-muted-foreground flex min-w-0 items-center gap-1.5 font-medium',
          style.label
        )}
      >
        <props.icon className='size-3 shrink-0' aria-hidden='true' />
        <span className='truncate' title={props.title ?? props.label}>
          {props.label}
        </span>
      </span>
      {props.loading ? (
        <Skeleton className='h-5 w-16 max-w-full' />
      ) : (
        <span
          title={props.value}
          className={cn(
            'truncate font-mono font-semibold tabular-nums',
            style.value,
            props.valueClassName
          )}
        >
          {props.value}
        </span>
      )}
    </div>
  )
}
