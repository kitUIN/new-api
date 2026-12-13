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
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuthStore } from '@/stores/auth-store'
import dayjs from '@/lib/dayjs'
import {
  formatNumber,
  formatPercent,
  formatQuota,
  formatTimestamp,
} from '@/lib/format'
import { useDebounce } from '@/hooks/use-debounce'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { CompactDateTimeRangePicker } from '@/components/compact-date-time-range-picker'
import {
  getUpstreamWindowStats,
  type WindowQuery,
} from '@/features/dashboard/api'
import { toUnixTimeRange } from '@/features/dashboard/lib/filters'
import type { UpstreamWindowStat } from '@/features/dashboard/types'

const pageSize = 10

function WindowInterval(props: { row: UpstreamWindowStat }) {
  const { t } = useTranslation()
  const row = props.row
  // When a boundary is missing, label the observation rather than implying
  // that the first call started the cycle or the last poll ended it.
  const first = row.first_seen_at
    ? Math.min(row.first_seen_at, row.first_call)
    : row.first_call
  const last = Math.max(row.fetched_at ?? 0, row.last_call)
  return (
    <dl className='grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs tabular-nums'>
      <dt className='text-muted-foreground'>
        {row.started_at
          ? t('dashboardWindows.start')
          : t('dashboardWindows.firstObserved')}
      </dt>
      <dd>{formatTimestamp(row.started_at ?? first)}</dd>
      <dt className='text-muted-foreground'>
        {row.resets_at
          ? t('upstreamUsage.resetsAt')
          : t('dashboardWindows.lastObserved')}
      </dt>
      <dd>{formatTimestamp(row.resets_at ?? last)}</dd>
    </dl>
  )
}

function WindowRow(props: { row: UpstreamWindowStat; usd: Intl.NumberFormat }) {
  const { t } = useTranslation()
  const row = props.row
  const snapshot = row.snapshot
  const stats = snapshot?.window_stats
  const statusLabels = {
    current: t('Current'),
    historical: t('dashboardWindows.historical'),
    stale: t('dashboardWindows.stale'),
    unmatched: t('dashboardWindows.unmatched'),
  }
  return (
    <TableRow className='tabular-nums'>
      <TableCell className='pl-4'>
        <div className='flex max-w-60 flex-col gap-0.5'>
          <span
            className='truncate font-medium'
            title={row.provider_name || row.base_url}
          >
            {row.provider_name || row.base_url}
          </span>
          {row.provider_name && (
            <span
              className='text-muted-foreground truncate'
              title={row.base_url}
            >
              {row.base_url}
            </span>
          )}
          {row.account_name && (
            <span className='truncate font-medium' title={row.account_name}>
              {row.account_name}
            </span>
          )}
          <span>
            {t('upstreamUsage.remoteId')} #{row.account_id}
            {row.local_account_id && (
              <span className='text-muted-foreground'>
                {' '}
                · {t('upstreamUsage.localId')} #{row.local_account_id}
              </span>
            )}
          </span>
          {row.email && row.email !== row.account_name && (
            <span className='text-muted-foreground truncate'>{row.email}</span>
          )}
        </div>
      </TableCell>
      <TableCell>
        <div className='flex flex-col gap-1'>
          <Badge variant={row.status === 'current' ? 'secondary' : 'outline'}>
            {statusLabels[row.status]}
          </Badge>
          <code className='max-w-[24ch] break-all whitespace-normal select-all'>
            {row.window_id}
          </code>
        </div>
      </TableCell>
      <TableCell>
        <WindowInterval row={row} />
      </TableCell>
      <TableCell>
        <div
          title={`${t('dashboardWindows.calls')}: ${formatTimestamp(row.first_call)} – ${formatTimestamp(row.last_call)}`}
        >
          {t('Local')}
        </div>
        <div
          className='text-muted-foreground'
          title={
            row.fetched_at
              ? `${t('upstreamUsage.fetchedAt')}: ${formatTimestamp(row.fetched_at)}`
              : undefined
          }
        >
          {t('Upstream')}
        </div>
      </TableCell>
      <TableCell className='text-right'>
        <div>{formatNumber(row.requests)}</div>
        <div className='text-muted-foreground'>
          {stats?.requests == null ? '—' : formatNumber(stats.requests)}
        </div>
      </TableCell>
      <TableCell className='text-right'>
        <div
          title={`${t('Input')}: ${formatNumber(row.prompt_tokens)} · ${t('Output')}: ${formatNumber(row.completion_tokens)}`}
        >
          {formatNumber(row.prompt_tokens + row.completion_tokens)}
        </div>
        <div className='text-muted-foreground'>
          {stats?.tokens == null ? '—' : formatNumber(stats.tokens)}
        </div>
      </TableCell>
      <TableCell className='text-right'>
        <div>{formatQuota(row.quota)}</div>
        <div className='text-muted-foreground'>
          {stats?.cost == null ? '—' : props.usd.format(stats.cost)}
        </div>
      </TableCell>
      <TableCell className='pr-4 text-right'>
        <div>
          {snapshot?.utilization == null
            ? '—'
            : formatPercent(snapshot.utilization)}
        </div>
      </TableCell>
    </TableRow>
  )
}

export default function WindowStats() {
  const { t } = useTranslation()
  const [range, setRange] = useState(() => {
    const today = dayjs()
    return {
      start: today.subtract(29, 'day').startOf('day').toDate(),
      end: today.endOf('day').toDate(),
    }
  })
  const [search, setSearch] = useState('')
  const [username, setUsername] = useState('')
  const filters = {
    ...toUnixTimeRange(range),
    username: useDebounce(username.trim(), 350) || undefined,
    keyword: useDebounce(search.trim(), 350) || undefined,
  }
  const userId = useAuthStore((state) => state.auth.user?.id)
  return (
    <div className='overflow-hidden rounded-lg border'>
      <div className='flex flex-wrap items-center gap-2 px-4 pt-4'>
        <CompactDateTimeRangePicker
          start={range.start}
          end={range.end}
          onChange={({ start, end }) => {
            if (start && end && start <= end) setRange({ start, end })
          }}
          className='max-w-full text-xs sm:w-auto'
        />
        <Input
          aria-label={t('Username')}
          placeholder={t('Username')}
          className='w-full sm:w-40'
          value={username}
          onChange={(event) => setUsername(event.target.value)}
        />
        <Input
          type='search'
          className='w-full sm:ml-auto sm:w-72'
          aria-label={t('dashboardWindows.search')}
          placeholder={t('dashboardWindows.search')}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
      </div>
      <WindowResults
        key={JSON.stringify([userId, filters])}
        userId={userId}
        filters={filters}
      />
    </div>
  )
}

function WindowResults(props: { userId?: number; filters: WindowQuery }) {
  const { t, i18n } = useTranslation()
  const [page, setPage] = useState(1)
  const params = { ...props.filters, p: page, page_size: pageSize }
  const query = useQuery({
    queryKey: ['dashboard', 'admin', 'seven-day-windows', props.userId, params],
    queryFn: ({ signal }) => getUpstreamWindowStats(params, signal),
    placeholderData: keepPreviousData,
    staleTime: 15_000,
    gcTime: 60_000,
    retry: 1,
  })
  const usd = useMemo(
    () =>
      new Intl.NumberFormat(i18n.language, {
        style: 'currency',
        currency: 'USD',
        maximumFractionDigits: 4,
      }),
    [i18n.language]
  )
  const rows = query.data?.items ?? []
  const pages = Math.ceil((query.data?.total ?? 0) / pageSize)
  const current = query.data?.page ?? page
  if (query.isPending) return <Skeleton className='m-4 h-48' />
  if (query.isError)
    return (
      <div
        role='alert'
        className='flex items-center justify-center gap-3 p-8 text-sm'
      >
        {t('Failed to load')}
        <Button
          variant='outline'
          size='sm'
          onClick={() => void query.refetch()}
        >
          {t('Retry')}
        </Button>
      </div>
    )
  return (
    <div aria-busy={query.isFetching}>
      <div className='flex flex-wrap items-center gap-3 border-b px-4 py-3'>
        <p className='text-muted-foreground min-w-52 flex-1 text-xs leading-relaxed'>
          {t('dashboardWindows.hint')}
        </p>
        <span aria-live='polite' className='text-xs tabular-nums'>
          {t('Total:')} {formatNumber(query.data.total)}
        </span>
        <Button
          variant='outline'
          size='icon-sm'
          disabled={query.isFetching}
          aria-label={t('Refresh')}
          onClick={() => void query.refetch()}
        >
          <RefreshCw
            className={
              query.isFetching ? 'motion-safe:animate-spin' : undefined
            }
          />
        </Button>
      </div>
      {!rows.length ? (
        <p
          className='text-muted-foreground p-8 text-center text-sm'
          role='status'
        >
          {props.filters.keyword
            ? t('No results found')
            : t('dashboardWindows.empty')}
        </p>
      ) : (
        <Table aria-label={t('dashboardWindows.title')}>
          <TableHeader>
            <TableRow className='tabular-nums'>
              <TableHead className='pl-4'>{t('upstreamUsage.title')}</TableHead>
              <TableHead>{t('dashboardWindows.id')}</TableHead>
              <TableHead>{t('dashboardWindows.period')}</TableHead>
              <TableHead>{t('Source')}</TableHead>
              <TableHead className='text-right'>
                {t('upstreamUsage.requests')}
              </TableHead>
              <TableHead className='text-right'>{t('Total Tokens')}</TableHead>
              <TableHead className='text-right'>{t('Cost')}</TableHead>
              <TableHead className='pr-4 text-right'>
                {t('upstreamUsage.usedShort')}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((row) => (
              <WindowRow key={row.window_key} row={row} usd={usd} />
            ))}
          </TableBody>
        </Table>
      )}
      {pages > 1 && (
        <div className='flex items-center justify-end gap-2 border-t px-4 py-2 text-xs tabular-nums'>
          <Button
            variant='outline'
            size='icon-sm'
            aria-label={t('Previous page')}
            disabled={query.isPlaceholderData || current === 1}
            onClick={() => setPage(current - 1)}
          >
            <ChevronLeft />
          </Button>
          {current} / {pages}
          <Button
            variant='outline'
            size='icon-sm'
            aria-label={t('Next page')}
            disabled={query.isPlaceholderData || current === pages}
            onClick={() => setPage(current + 1)}
          >
            <ChevronRight />
          </Button>
        </div>
      )}
    </div>
  )
}
