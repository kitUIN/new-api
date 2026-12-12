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
import { Skeleton } from '@/components/ui/skeleton'
import { VIEW_MODES, type ViewMode } from '../constants'

export interface LoadingSkeletonProps {
  viewMode?: ViewMode
}

export function LoadingSkeleton(props: LoadingSkeletonProps) {
  const viewMode = props.viewMode ?? VIEW_MODES.CARD

  return (
    <div className='space-y-5'>
      <div className='space-y-1.5'>
        <Skeleton className='h-8 w-40' />
        <Skeleton className='h-4 w-52' />
      </div>
      <Skeleton className='h-10 w-full rounded-lg' />
      <FilterBarSkeleton />
      {viewMode === VIEW_MODES.TABLE ? (
        <TableContentSkeleton />
      ) : (
        <CardContentSkeleton />
      )}
    </div>
  )
}

function CardContentSkeleton() {
  return (
    <div className='grid grid-cols-1 gap-3 sm:gap-4 md:grid-cols-2 lg:grid-cols-3'>
      {Array.from({ length: 9 }).map((_, i) => (
        <div
          key={i}
          className='border-border/90 bg-card dark:border-border/80 dark:bg-card/75 flex flex-col rounded-xl border p-4 shadow-[0_1px_2px_0_rgb(0_0_0/0.04)] sm:p-4.5 dark:shadow-none'
        >
          <div className='flex items-start justify-between gap-2.5'>
            <div className='flex min-w-0 flex-1 items-start gap-3'>
              <Skeleton className='size-10 shrink-0 rounded-md' />
              <div className='min-w-0 flex-1 space-y-1.5'>
                <Skeleton className='h-4 w-36' />
                <Skeleton className='h-3 w-20' />
              </div>
            </div>
            <Skeleton className='size-7 shrink-0 rounded-md' />
          </div>
          <div className='mt-3 space-y-1.5'>
            <Skeleton className='h-3.5 w-full' />
            <Skeleton className='h-3.5 w-4/5' />
          </div>
          <div className='border-border/75 bg-muted/50 dark:border-border/60 dark:bg-muted/25 mt-3 rounded-lg border px-3 py-2.5'>
            <div className='border-border/60 mb-2 flex items-center justify-between border-b pb-2'>
              <Skeleton className='h-5 w-20 rounded-full' />
              <Skeleton className='h-3.5 w-10' />
            </div>
            <div className='grid grid-cols-3 gap-2'>
              <div className='space-y-1'>
                <Skeleton className='h-3 w-10' />
                <Skeleton className='h-4 w-12' />
              </div>
              <div className='space-y-1'>
                <Skeleton className='h-3 w-10' />
                <Skeleton className='h-4 w-12' />
              </div>
              <div className='space-y-1'>
                <Skeleton className='h-3 w-10' />
                <Skeleton className='h-4 w-12' />
              </div>
            </div>
          </div>
          <div className='mt-3 flex items-center gap-1.5'>
            <Skeleton className='h-5 w-14 rounded-full' />
            <Skeleton className='h-5 w-16 rounded-full' />
            <Skeleton className='h-5 w-12 rounded-full' />
          </div>
          <div className='mt-auto pt-3'>
            <div className='border-border/60 flex items-center justify-between border-t pt-2.5'>
              <Skeleton className='h-5 w-20 rounded-full' />
              <Skeleton className='h-4 w-12' />
            </div>
          </div>
        </div>
      ))}
    </div>
  )
}

function FilterBarSkeleton() {
  return (
    <div className='space-y-3'>
      <div className='flex items-center gap-3'>
        <div className='flex flex-1 flex-wrap items-center gap-2'>
          {[80, 90, 75, 85, 70].map((width, i) => (
            <Skeleton
              key={i}
              className='h-8 rounded-lg'
              style={{ width: `${width}px` }}
            />
          ))}
        </div>
        <div className='flex items-center gap-2'>
          <Skeleton className='h-8 w-24 rounded-lg' />
          <Skeleton className='h-8 w-20 rounded-lg' />
          <Skeleton className='h-8 w-24' />
          <Skeleton className='h-8 w-20 rounded-lg' />
        </div>
      </div>
      <Skeleton className='h-5 w-24' />
    </div>
  )
}

function TableContentSkeleton() {
  const columns = [
    { width: 200 },
    { width: 100 },
    { width: 100 },
    { width: 100 },
    { width: 80 },
    { width: 100 },
  ]

  return (
    <div className='space-y-4'>
      <div className='overflow-hidden rounded-lg border'>
        <div className='bg-muted/30 border-b px-4 py-3'>
          <div className='flex items-center gap-4'>
            {columns.map((col, i) => (
              <Skeleton
                key={i}
                className='h-4'
                style={{ width: `${col.width}px` }}
              />
            ))}
          </div>
        </div>
        {Array.from({ length: 10 }).map((_, i) => (
          <div
            key={i}
            className='flex items-center gap-4 border-b px-4 py-3 last:border-b-0'
          >
            {columns.map((col, j) => (
              <Skeleton
                key={j}
                className='h-5'
                style={{ width: `${col.width}px` }}
              />
            ))}
          </div>
        ))}
      </div>
      <div className='flex items-center justify-between'>
        <Skeleton className='h-5 w-32' />
        <div className='flex items-center gap-2'>
          {Array.from({ length: 4 }).map((_, i) => (
            <Skeleton key={i} className='size-8' />
          ))}
        </div>
      </div>
    </div>
  )
}
