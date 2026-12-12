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
import { useId, useState } from 'react'
import { Ban, Check, Lock, RotateCcw, SlidersHorizontal } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { StatusBadge } from '@/components/status-badge'

interface DividendGroupFilterProps {
  models?: boolean
  groups: string[]
  excludedGroups: string[]
  paid: boolean
  disabled: boolean
  onToggleGroup: (group: string, excluded: boolean) => void
  onReset: () => void
}

export function DividendGroupFilter({
  models,
  groups,
  excludedGroups,
  paid,
  disabled,
  onToggleGroup,
  onReset,
}: DividendGroupFilterProps) {
  const { t } = useTranslation()
  const heading = useId()
  const [search, setSearch] = useState('')

  if (groups.length === 0) return null

  const excludedSet = new Set(excludedGroups)
  const excludedCount = groups.filter((group) => excludedSet.has(group)).length
  const term = groups.length > 12 ? search.trim().toLowerCase() : ''
  const visible = groups.filter((group) => group.toLowerCase().includes(term))

  return (
    <section
      aria-labelledby={heading}
      className='bg-card rounded-xl border shadow-xs'
    >
      <div className='border-border/60 flex flex-wrap items-center justify-between gap-3 border-b px-4 py-3 sm:px-5'>
        <div className='flex min-w-0 flex-wrap items-center gap-2.5'>
          <SlidersHorizontal
            className='text-muted-foreground size-4 shrink-0'
            aria-hidden='true'
          />
          <h3 id={heading} className='text-sm font-semibold tracking-tight'>
            {models
              ? t('temporary.excludeModels')
              : t('dividend.excludeGroups')}
          </h3>
          <StatusBadge
            copyable={false}
            size='sm'
            variant={excludedCount > 0 ? 'warning' : 'success'}
            label={
              excludedCount > 0
                ? t('dividend.groupsExcludedCount', {
                    excluded: excludedCount,
                    total: groups.length,
                  })
                : t('dividend.groupsAllIncluded', { count: groups.length })
            }
          />
          {paid && (
            <StatusBadge
              copyable={false}
              size='sm'
              variant='neutral'
              icon={Lock}
              label={t('dividend.statusPaid')}
            />
          )}
        </div>

        {!paid && excludedCount > 0 && (
          <Button
            type='button'
            variant='ghost'
            size='sm'
            disabled={disabled}
            onClick={onReset}
            className='text-muted-foreground hover:text-foreground h-7 cursor-pointer gap-1.5 px-2.5 text-xs'
          >
            <RotateCcw className='size-3.5' aria-hidden='true' />
            {t('Reset')}
          </Button>
        )}
      </div>

      <div className='px-4 py-3.5 sm:px-5 sm:py-4'>
        {groups.length > 12 && (
          <Input
            type='search'
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            className='mb-3 max-w-xs'
            aria-label={t('Search')}
            placeholder={t('Search')}
          />
        )}
        <div className='flex max-h-60 flex-wrap gap-2 overflow-y-auto p-1'>
          {visible.length === 0 && (
            <span className='text-muted-foreground text-sm'>
              {t('No results found')}
            </span>
          )}
          {visible.map((group) => {
            const isExcluded = excludedSet.has(group)
            const displayName = group || t('Unknown')
            return (
              <label
                key={group}
                className={cn(
                  'group relative inline-flex min-h-9 items-center gap-2 rounded-lg border px-3 py-1.5 text-sm transition-colors duration-150 select-none',
                  'focus-within:ring-ring focus-within:ring-2 focus-within:ring-offset-1',
                  disabled ? 'cursor-not-allowed opacity-70' : 'cursor-pointer',
                  isExcluded
                    ? 'border-destructive/35 bg-destructive/[0.06] text-muted-foreground hover:bg-destructive/[0.1]'
                    : 'border-border bg-background text-foreground hover:border-foreground/25 hover:bg-muted/40'
                )}
              >
                <Checkbox
                  checked={isExcluded}
                  disabled={disabled}
                  onCheckedChange={(checked) =>
                    onToggleGroup(group, Boolean(checked))
                  }
                  className='sr-only'
                />
                {isExcluded ? (
                  <Ban
                    className='text-destructive size-3.5 shrink-0'
                    aria-hidden='true'
                  />
                ) : (
                  <Check
                    className='text-success size-3.5 shrink-0'
                    aria-hidden='true'
                  />
                )}
                <span
                  className={cn(
                    'font-medium break-all',
                    isExcluded && 'decoration-destructive/60 line-through'
                  )}
                >
                  {displayName}
                </span>
                {isExcluded && (
                  <span className='bg-destructive/15 text-destructive rounded-full px-1.5 py-0.5 text-[10px] leading-none font-medium'>
                    {t('dividend.excludedTag')}
                  </span>
                )}
              </label>
            )
          })}
        </div>
      </div>
    </section>
  )
}
