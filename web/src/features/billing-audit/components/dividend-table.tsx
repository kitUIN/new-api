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
import { useMemo, useState } from 'react'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ChevronLeft,
  ChevronRight,
  RotateCcw,
  Search,
  Users,
  X,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { EmptyState } from '@/components/empty-state'
import { StatusBadge } from '@/components/status-badge'
import { auditMoney } from '../lib'
import type { DividendPlan } from '../types'

type FilterTab = 'all' | 'included' | 'excluded'
type SortField = 'dividend' | 'eligible' | 'usage'
type SortDirection = 'desc' | 'asc'

const PAGE_SIZE = 20

interface DividendTableProps {
  plan: DividendPlan
  paid: boolean
  disabled: boolean
  excludedUsers: number[]
  onExclude: (id: number, excluded: boolean) => void
  onResetUsers: () => void
}

export function DividendTableSkeleton() {
  return (
    <div className='bg-card overflow-hidden rounded-xl border'>
      <div className='border-border/60 flex flex-wrap items-center justify-between gap-3 border-b px-4 py-3.5 sm:px-5'>
        <div className='flex items-center gap-3'>
          <Skeleton className='h-5 w-28' />
          <Skeleton className='h-7 w-48 rounded-lg' />
        </div>
        <Skeleton className='h-9 w-60 rounded-lg' />
      </div>
      <div className='divide-border/50 divide-y px-4 sm:px-5'>
        {Array.from({ length: 6 }).map((_, index) => (
          <div
            key={index}
            className='flex items-center justify-between gap-4 py-3.5'
          >
            <div className='flex items-center gap-3'>
              <Skeleton className='size-8 rounded-full' />
              <div className='space-y-1.5'>
                <Skeleton className='h-4 w-28' />
                <Skeleton className='h-3 w-14' />
              </div>
            </div>
            <div className='flex items-center gap-6'>
              <Skeleton className='hidden h-4 w-20 sm:block' />
              <Skeleton className='h-4 w-24' />
              <Skeleton className='h-4 w-20' />
              <Skeleton className='h-5 w-10 rounded-full' />
            </div>
          </div>
        ))}
      </div>
    </div>
  )
}

function SortIcon(props: {
  field: SortField
  activeField: SortField
  direction: SortDirection
}) {
  if (props.field !== props.activeField) {
    return (
      <ArrowUpDown
        className='text-muted-foreground/50 size-3.5 shrink-0'
        aria-hidden='true'
      />
    )
  }
  return props.direction === 'desc' ? (
    <ArrowDown
      className='text-foreground size-3.5 shrink-0'
      aria-hidden='true'
    />
  ) : (
    <ArrowUp className='text-foreground size-3.5 shrink-0' aria-hidden='true' />
  )
}

export function DividendTable({
  plan,
  paid,
  disabled,
  excludedUsers,
  onExclude,
  onResetUsers,
}: DividendTableProps) {
  const { t } = useTranslation()
  const [search, setSearch] = useState('')
  const [filterTab, setFilterTab] = useState<FilterTab>('all')
  const [sortField, setSortField] = useState<SortField>('dividend')
  const [sortDirection, setSortDirection] = useState<SortDirection>('desc')
  const [page, setPage] = useState(1)

  const excludedSet = useMemo(() => new Set(excludedUsers), [excludedUsers])

  const counts = useMemo(() => {
    let excluded = 0
    for (const user of plan.users) {
      if (excludedSet.has(user.user_id)) excluded += 1
    }
    return {
      all: plan.users.length,
      included: plan.users.length - excluded,
      excluded,
    }
  }, [plan.users, excludedSet])

  const excludedUserItems = useMemo(
    () =>
      excludedUsers.map((id) => {
        const match = plan.users.find((u) => u.user_id === id)
        return {
          id,
          label: match?.username || `#${id}`,
        }
      }),
    [excludedUsers, plan.users]
  )

  const rows = useMemo(() => {
    const term = search.trim().toLowerCase()
    const filtered = plan.users.filter((row) => {
      const isExcluded = excludedSet.has(row.user_id)
      if (filterTab === 'included' && isExcluded) return false
      if (filterTab === 'excluded' && !isExcluded) return false
      if (!term) return true
      return (
        row.username.toLowerCase().includes(term) ||
        String(row.user_id).includes(term)
      )
    })

    const factor = sortDirection === 'desc' ? -1 : 1
    return [...filtered].sort((a, b) => {
      const primary = (a[sortField] - b[sortField]) * factor
      if (primary !== 0) return primary
      const fallback = b.usage - a.usage
      if (fallback !== 0) return fallback
      return a.user_id - b.user_id
    })
  }, [plan.users, excludedSet, filterTab, search, sortField, sortDirection])

  const pages = Math.max(1, Math.ceil(rows.length / PAGE_SIZE))
  const current = Math.min(page, pages)
  const pageStart = (current - 1) * PAGE_SIZE
  const pageRows = rows.slice(pageStart, pageStart + PAGE_SIZE)

  const quotaPerUnit = Number(plan.quota_per_unit) || 1
  const money = (quota: number) => auditMoney(quota / quotaPerUnit)

  const toggleSort = (field: SortField) => {
    if (sortField === field) {
      setSortDirection((prev) => (prev === 'desc' ? 'asc' : 'desc'))
    } else {
      setSortField(field)
      setSortDirection('desc')
    }
    setPage(1)
  }

  const tabs: { key: FilterTab; label: string; count: number }[] = [
    { key: 'all', label: t('dividend.filterAll'), count: counts.all },
    {
      key: 'included',
      label: t('dividend.filterIncluded'),
      count: counts.included,
    },
    {
      key: 'excluded',
      label: t('dividend.filterExcluded'),
      count: counts.excluded,
    },
  ]

  return (
    <section
      aria-labelledby='dividend-details-heading'
      className='bg-card overflow-hidden rounded-xl border shadow-xs'
    >
      {/* Toolbar */}
      <div className='border-border/60 flex flex-col gap-3 border-b px-4 py-3.5 sm:flex-row sm:items-center sm:justify-between sm:px-5'>
        <div className='flex flex-wrap items-center gap-3'>
          <h3
            id='dividend-details-heading'
            className='text-sm font-semibold tracking-tight sm:text-base'
          >
            {paid ? t('temporary.paidDetails') : t('dividend.details')}
          </h3>

          <div
            role='tablist'
            aria-label={t('dividend.details')}
            className='bg-muted/70 inline-flex items-center rounded-lg p-0.5'
          >
            {tabs.map((tab) => {
              const active = filterTab === tab.key
              return (
                <button
                  key={tab.key}
                  type='button'
                  role='tab'
                  aria-selected={active}
                  onClick={() => {
                    setFilterTab(tab.key)
                    setPage(1)
                  }}
                  className={cn(
                    'inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-colors duration-150',
                    active
                      ? 'bg-background text-foreground shadow-2xs'
                      : 'text-muted-foreground hover:text-foreground'
                  )}
                >
                  <span>{tab.label}</span>
                  <span
                    className={cn(
                      'font-mono text-[11px] tabular-nums',
                      active
                        ? 'text-muted-foreground'
                        : 'text-muted-foreground/70'
                    )}
                  >
                    {tab.count}
                  </span>
                </button>
              )
            })}
          </div>
        </div>

        <div className='relative w-full sm:w-64'>
          <Search
            className='text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2'
            aria-hidden='true'
          />
          <Input
            type='search'
            className='h-9 pr-8 pl-8 text-sm'
            aria-label={t('dividend.search')}
            placeholder={t('dividend.search')}
            value={search}
            onChange={(event) => {
              setSearch(event.target.value)
              setPage(1)
            }}
          />
          {search && (
            <button
              type='button'
              aria-label={t('dividend.clearFilters')}
              onClick={() => {
                setSearch('')
                setPage(1)
              }}
              className='text-muted-foreground hover:text-foreground absolute top-1/2 right-2 -translate-y-1/2 cursor-pointer rounded-sm p-0.5 transition-colors'
            >
              <X className='size-3.5' aria-hidden='true' />
            </button>
          )}
        </div>
      </div>

      {/* Excluded users quick-manage strip */}
      {excludedUserItems.length > 0 && (
        <div className='border-border/60 bg-muted/25 flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5 sm:px-5'>
          <div className='flex flex-wrap items-center gap-1.5'>
            <span className='text-muted-foreground mr-1 text-xs font-medium'>
              {t('dividend.excludedUsersBar', {
                count: excludedUserItems.length,
              })}
              :
            </span>
            {excludedUserItems.map((item) => (
              <span
                key={item.id}
                className='border-destructive/30 bg-destructive/[0.07] text-foreground inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-xs'
              >
                <span className='max-w-36 truncate font-medium'>
                  {item.label}
                </span>
                {!paid && (
                  <button
                    type='button'
                    disabled={disabled}
                    aria-label={t('dividend.excludeNamedUser', {
                      user: item.label,
                    })}
                    onClick={() => onExclude(item.id, false)}
                    className='text-muted-foreground hover:text-destructive -mr-0.5 cursor-pointer rounded-full p-0.5 transition-colors disabled:cursor-not-allowed disabled:opacity-50'
                  >
                    <X className='size-3' aria-hidden='true' />
                  </button>
                )}
              </span>
            ))}
          </div>
          {!paid && (
            <Button
              type='button'
              variant='ghost'
              size='sm'
              disabled={disabled}
              onClick={onResetUsers}
              className='text-muted-foreground hover:text-foreground h-7 cursor-pointer gap-1.5 px-2 text-xs'
            >
              <RotateCcw className='size-3' aria-hidden='true' />
              {t('dividend.resetUsers')}
            </Button>
          )}
        </div>
      )}

      {/* Main data table or empty state */}
      {plan.users.length === 0 ? (
        <EmptyState
          icon={Users}
          title={t('No data')}
          description={t('dividend.noPayout')}
          className='min-h-[220px]'
        />
      ) : (
        <div className='overflow-x-auto'>
          <Table>
            <TableHeader>
              <TableRow className='bg-muted/30 hover:bg-muted/30'>
                <TableHead className='pl-4 sm:pl-5'>{t('User')}</TableHead>
                <TableHead className='text-right'>
                  <button
                    type='button'
                    onClick={() => toggleSort('usage')}
                    className='hover:text-foreground ml-auto inline-flex cursor-pointer items-center gap-1 font-medium transition-colors'
                  >
                    {t('dividend.monthUsage')}
                    <SortIcon
                      field='usage'
                      activeField={sortField}
                      direction={sortDirection}
                    />
                  </button>
                </TableHead>
                <TableHead className='text-right'>
                  <button
                    type='button'
                    onClick={() => toggleSort('eligible')}
                    className='hover:text-foreground ml-auto inline-flex cursor-pointer items-center gap-1 font-medium transition-colors'
                  >
                    {t('dividend.eligible')} / {t('dividend.share')}
                    <SortIcon
                      field='eligible'
                      activeField={sortField}
                      direction={sortDirection}
                    />
                  </button>
                </TableHead>
                <TableHead className='text-right'>
                  <button
                    type='button'
                    onClick={() => toggleSort('dividend')}
                    className='hover:text-foreground ml-auto inline-flex cursor-pointer items-center gap-1 font-medium transition-colors'
                  >
                    {t('dividend.amount')}
                    <SortIcon
                      field='dividend'
                      activeField={sortField}
                      direction={sortDirection}
                    />
                  </button>
                </TableHead>
                <TableHead className='pr-4 text-right sm:pr-5'>
                  {t('dividend.participation')}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {pageRows.map((row) => {
                const isExcluded = excludedSet.has(row.user_id)
                const shareRatio =
                  plan.eligible > 0 && row.eligible > 0
                    ? (row.eligible / plan.eligible) * 100
                    : 0
                const isPartial =
                  !isExcluded && row.eligible > 0 && row.eligible < row.usage
                const initial = (row.username.trim()[0] || '#').toUpperCase()

                return (
                  <TableRow
                    key={row.user_id}
                    className={cn(
                      'transition-colors duration-150',
                      isExcluded && 'bg-muted/20 opacity-65'
                    )}
                  >
                    {/* User Identity */}
                    <TableCell className='py-3 pl-4 sm:pl-5'>
                      <div className='flex items-center gap-3'>
                        <div
                          aria-hidden='true'
                          className={cn(
                            'flex size-8 shrink-0 items-center justify-center rounded-full text-xs font-semibold',
                            isExcluded
                              ? 'bg-muted text-muted-foreground'
                              : row.dividend > 0
                                ? 'bg-success/12 text-success'
                                : 'bg-muted text-foreground/80'
                          )}
                        >
                          {initial}
                        </div>
                        <div className='min-w-0'>
                          <div className='flex flex-wrap items-center gap-1.5'>
                            <span
                              className={cn(
                                'truncate font-medium',
                                isExcluded && 'line-through'
                              )}
                            >
                              {row.username}
                            </span>
                            {isExcluded && (
                              <StatusBadge
                                copyable={false}
                                size='sm'
                                variant='danger'
                                label={t('dividend.excludedTag')}
                              />
                            )}
                            {isPartial && (
                              <StatusBadge
                                copyable={false}
                                size='sm'
                                variant='info'
                                label={t('dividend.partialEligible')}
                              />
                            )}
                          </div>
                          <div className='text-muted-foreground font-mono text-xs tabular-nums'>
                            #{row.user_id}
                          </div>
                        </div>
                      </div>
                    </TableCell>

                    {/* Monthly Spending */}
                    <TableCell className='text-muted-foreground py-3 text-right font-mono text-sm tabular-nums'>
                      {money(row.usage)}
                    </TableCell>

                    {/* Eligible Spending + Share Bar */}
                    <TableCell className='py-3 text-right'>
                      <div className='flex flex-col items-end gap-1'>
                        <div className='flex items-baseline justify-end gap-2 font-mono text-sm tabular-nums'>
                          <span
                            className={cn(
                              isExcluded || row.eligible <= 0
                                ? 'text-muted-foreground'
                                : 'text-foreground font-medium'
                            )}
                          >
                            {money(row.eligible)}
                          </span>
                          <span className='text-muted-foreground w-12 text-right text-xs'>
                            {shareRatio.toFixed(1)}%
                          </span>
                        </div>
                        <div
                          aria-hidden='true'
                          className='bg-muted h-1.5 w-32 overflow-hidden rounded-full'
                        >
                          <div
                            className={cn(
                              'h-full rounded-full transition-all duration-300',
                              isExcluded
                                ? 'bg-muted-foreground/30'
                                : 'bg-success/80'
                            )}
                            style={{
                              width: `${Math.min(100, Math.max(shareRatio > 0 ? 3 : 0, shareRatio))}%`,
                            }}
                          />
                        </div>
                      </div>
                    </TableCell>

                    {/* Dividend Amount */}
                    <TableCell className='py-3 text-right font-mono text-sm tabular-nums'>
                      <span
                        className={cn(
                          'font-semibold',
                          row.dividend > 0 && !isExcluded
                            ? 'text-success'
                            : 'text-muted-foreground font-normal'
                        )}
                      >
                        {row.dividend > 0 && !isExcluded
                          ? `+${money(row.dividend)}`
                          : money(row.dividend)}
                      </span>
                    </TableCell>

                    {/* Participation Switch / Snapshot Status */}
                    <TableCell className='py-3 pr-4 text-right sm:pr-5'>
                      {paid ? (
                        <div className='flex justify-end'>
                          <StatusBadge
                            copyable={false}
                            size='sm'
                            variant={isExcluded ? 'neutral' : 'success'}
                            label={
                              isExcluded
                                ? t('dividend.excludedTag')
                                : t('dividend.includedTag')
                            }
                          />
                        </div>
                      ) : (
                        <div className='inline-flex items-center justify-end gap-2'>
                          <span className='text-muted-foreground hidden text-xs sm:inline'>
                            {isExcluded
                              ? t('dividend.excludedTag')
                              : t('dividend.includedTag')}
                          </span>
                          <Switch
                            aria-label={t('dividend.excludeNamedUser', {
                              user: row.username,
                            })}
                            checked={!isExcluded}
                            disabled={disabled}
                            onCheckedChange={(participating) =>
                              onExclude(row.user_id, !participating)
                            }
                            className='cursor-pointer'
                          />
                        </div>
                      )}
                    </TableCell>
                  </TableRow>
                )
              })}

              {pageRows.length === 0 && (
                <TableRow>
                  <TableCell colSpan={5} className='py-10 text-center'>
                    <div className='flex flex-col items-center gap-2'>
                      <p className='text-muted-foreground text-sm'>
                        {t('dividend.noMatchingUsers')}
                      </p>
                      {(search || filterTab !== 'all') && (
                        <Button
                          type='button'
                          variant='outline'
                          size='sm'
                          onClick={() => {
                            setSearch('')
                            setFilterTab('all')
                            setPage(1)
                          }}
                          className='cursor-pointer'
                        >
                          {t('dividend.clearFilters')}
                        </Button>
                      )}
                    </div>
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </div>
      )}

      {/* Footer / Pagination */}
      {rows.length > 0 && (
        <div className='border-border/60 flex flex-wrap items-center justify-between gap-3 border-t px-4 py-3 text-xs sm:px-5 sm:text-sm'>
          <span className='text-muted-foreground tabular-nums'>
            {t('dividend.showingRange', {
              from: pageStart + 1,
              to: Math.min(pageStart + PAGE_SIZE, rows.length),
              total: rows.length,
            })}
          </span>
          {pages > 1 && (
            <div className='flex items-center gap-2'>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={current <= 1}
                onClick={() => setPage(current - 1)}
                className='h-8 cursor-pointer gap-1 px-2.5'
              >
                <ChevronLeft className='size-3.5' aria-hidden='true' />
                {t('Previous')}
              </Button>
              <span className='text-muted-foreground px-1 font-mono text-xs tabular-nums'>
                {current} / {pages}
              </span>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={current >= pages}
                onClick={() => setPage(current + 1)}
                className='h-8 cursor-pointer gap-1 px-2.5'
              >
                {t('Next')}
                <ChevronRight className='size-3.5' aria-hidden='true' />
              </Button>
            </div>
          )}
        </div>
      )}
    </section>
  )
}
