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
import { useState, useCallback, useMemo, type ReactNode } from 'react'
import { hashKey, useQueryClient } from '@tanstack/react-query'
import { useNavigate, getRouteApi } from '@tanstack/react-router'
import { type Table } from '@tanstack/react-table'
import { useMediaQuery } from '@/hooks'
import { Eye, EyeOff, RefreshCw, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useIsAdmin } from '@/hooks/use-admin'
import { useStatus } from '@/hooks/use-status'
import { Button } from '@/components/ui/button'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { CompactDateTimeRangePicker } from '@/components/compact-date-time-range-picker'
import { LOG_TYPE_ALL_VALUE, LOG_TYPE_FILTERS } from '../constants'
import { buildSearchParams } from '../lib/filter'
import { getDefaultTimeRange } from '../lib/utils'
import type { CommonLogFilters } from '../types'
import { CommonLogsStats } from './common-logs-stats'
import {
  LogsFilterField,
  LogsFilterInput,
  LogsFilterToolbar,
} from './logs-filter-toolbar'
import { useUsageLogsContext } from './usage-logs-provider'

const route = getRouteApi('/_authenticated/usage-logs/$section')
const logTypeValues = ['0', '1', '2', '3', '4', '5', '6', '10'] as const

type LogTypeValue = (typeof logTypeValues)[number]

function isLogTypeValue(value: string): value is LogTypeValue {
  return (logTypeValues as readonly string[]).includes(value)
}

function LogFilterSelect(props: {
  label: string
  value: string
  items: { value: string; label: string }[]
  onChange: (value: string) => void
}) {
  const isMobile = useMediaQuery('(max-width: 640px)')
  // A portaled menu outside the mobile drawer cannot receive pointer events.
  if (isMobile) {
    return (
      <NativeSelect
        className='w-full'
        aria-label={props.label}
        value={props.value}
        onChange={(event) => props.onChange(event.target.value)}
      >
        {props.items.map((item) => (
          <NativeSelectOption key={item.value} value={item.value}>
            {item.label}
          </NativeSelectOption>
        ))}
      </NativeSelect>
    )
  }
  return (
    <LogsFilterField>
      <Select
        items={props.items}
        value={props.value}
        onValueChange={(value) => props.onChange(value ?? '')}
      >
        <SelectTrigger aria-label={props.label}>
          <SelectValue className='min-w-0'>
            <span className='truncate'>
              {props.items.find((item) => item.value === props.value)?.label ??
                props.value}
            </span>
          </SelectValue>
        </SelectTrigger>
        <SelectContent
          alignItemWithTrigger={false}
          className='w-auto max-w-[calc(100vw-2rem)] min-w-(--anchor-width)'
        >
          <SelectGroup>
            {props.items.map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
    </LogsFilterField>
  )
}

interface CommonLogsFilterBarProps<TData> {
  table: Table<TData>
  actions?: ReactNode
  filteredUserName?: string
}

export function CommonLogsFilterBar<TData>(
  props: CommonLogsFilterBarProps<TData>
) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const searchParams = route.useSearch()
  const isAdmin = useIsAdmin()
  const { status } = useStatus()
  const {
    sensitiveVisible,
    setSensitiveVisible,
    autoRefresh,
    setAutoRefresh,
    markManualRefresh,
  } = useUsageLogsContext()
  const [searching, setSearching] = useState(false)

  const [filters, setFilters] = useState<CommonLogFilters>(() => {
    const { start, end } = getDefaultTimeRange()
    return { startTime: start, endTime: end }
  })
  const [logType, setLogType] = useState<LogTypeValue>(LOG_TYPE_ALL_VALUE)

  const nextFilterScope = hashKey([
    searchParams.startTime,
    searchParams.endTime,
    searchParams.channel,
    searchParams.model,
    searchParams.token,
    searchParams.group,
    searchParams.username,
    searchParams.userId,
    searchParams.requestClient,
    searchParams.requestId,
    searchParams.upstreamRequestId,
    searchParams.sessionKey,
    searchParams.type,
  ])
  const [filterScope, setFilterScope] = useState('')
  if (filterScope !== nextFilterScope) {
    setFilterScope(nextFilterScope)
    const { start, end } = getDefaultTimeRange()
    setFilters({
      startTime: searchParams.startTime
        ? new Date(searchParams.startTime)
        : start,
      endTime: searchParams.endTime ? new Date(searchParams.endTime) : end,
      channel: searchParams.channel || undefined,
      model: searchParams.model || undefined,
      token: searchParams.token || undefined,
      group: searchParams.group || undefined,
      username: searchParams.username || undefined,
      userId: searchParams.userId,
      requestClient: searchParams.requestClient || undefined,
      requestId: searchParams.requestId || undefined,
      upstreamRequestId: searchParams.upstreamRequestId || undefined,
      sessionKey: searchParams.sessionKey || undefined,
    })

    const typeArr = searchParams.type
    const nextLogType =
      Array.isArray(typeArr) &&
      typeArr.length === 1 &&
      isLogTypeValue(typeArr[0])
        ? typeArr[0]
        : LOG_TYPE_ALL_VALUE
    setLogType(nextLogType)
  }

  const handleChange = useCallback(
    (
      field: Exclude<keyof CommonLogFilters, 'userId'>,
      value: Date | string | undefined
    ) => {
      setFilters((prev) => ({
        ...prev,
        [field]: value,
        ...(field === 'username' && { userId: undefined }),
      }))
    },
    []
  )

  const handleApply = useCallback(async () => {
    markManualRefresh()
    setSearching(true)
    try {
      const filterParams = buildSearchParams(filters, 'common')
      await navigate({
        to: '/usage-logs/$section',
        params: { section: 'common' },
        search: {
          ...filterParams,
          type: [logType],
          page: 1,
        },
      })
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['logs'] }),
        queryClient.invalidateQueries({ queryKey: ['usage-logs-stats'] }),
      ])
    } finally {
      setSearching(false)
    }
  }, [filters, logType, navigate, queryClient, markManualRefresh])

  const handleReset = useCallback(async () => {
    markManualRefresh()
    setSearching(true)
    try {
      const { start, end } = getDefaultTimeRange()
      const resetFilters: CommonLogFilters = { startTime: start, endTime: end }
      setFilters(resetFilters)
      setLogType(LOG_TYPE_ALL_VALUE)

      await navigate({
        to: '/usage-logs/$section',
        params: { section: 'common' },
        search: {
          page: 1,
          type: [LOG_TYPE_ALL_VALUE],
          startTime: start.getTime(),
          endTime: end.getTime(),
        },
      })
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['logs'] }),
        queryClient.invalidateQueries({ queryKey: ['usage-logs-stats'] }),
      ])
    } finally {
      setSearching(false)
    }
  }, [navigate, queryClient, markManualRefresh])

  const handleKeyDown = useCallback(
    (e: React.KeyboardEvent) => {
      if (e.key === 'Enter') handleApply()
    },
    [handleApply]
  )

  const expandedFilterCount = [
    filters.token,
    isAdmin ? filters.username || filters.userId : undefined,
    isAdmin ? filters.channel : undefined,
    filters.requestId,
    filters.upstreamRequestId,
    filters.sessionKey,
  ].filter(Boolean).length
  const primaryFilterCount = [
    filters.model,
    filters.group,
    filters.requestClient,
    logType !== LOG_TYPE_ALL_VALUE,
  ].filter(Boolean).length
  const filterCount = primaryFilterCount + expandedFilterCount
  const clientItems = [
    { value: '', label: t('usageLogs.allClients') },
    ...(status?.request_clients ?? []).map((client) => ({
      value: client.id,
      label: client.name,
    })),
  ]
  const activeUser = props.filteredUserName || `#${searchParams.userId}`
  const sensitiveType = sensitiveVisible ? 'text' : 'password'
  const logTypeItems = useMemo(
    () =>
      LOG_TYPE_FILTERS.map((type) => ({
        value: type.value,
        label: t(type.label),
      })),
    [t]
  )

  const statsBar = (
    <div className='flex flex-wrap items-center gap-2'>
      {isAdmin && searchParams.userId && (
        <Button
          type='button'
          variant='secondary'
          size='sm'
          aria-label={`${t('Remove filter')}: ${t('User')}`}
          onClick={() => {
            markManualRefresh()
            void navigate({
              to: '/usage-logs/$section',
              params: { section: 'common' },
              search: (prev) => ({
                ...prev,
                userId: undefined,
                username: undefined,
                page: 1,
              }),
            })
          }}
        >
          <span className='max-w-48 truncate'>
            {t('User')}: {sensitiveVisible ? activeUser : '••••'}
          </span>
          <X data-icon='inline-end' aria-hidden='true' />
        </Button>
      )}
      <CommonLogsStats />
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant='ghost'
              size='icon'
              onClick={() => setSensitiveVisible(!sensitiveVisible)}
              aria-label={sensitiveVisible ? t('Hide') : t('Show')}
              className='text-muted-foreground hover:text-foreground size-7'
            />
          }
        >
          {sensitiveVisible ? <Eye /> : <EyeOff />}
        </TooltipTrigger>
        <TooltipContent>
          {sensitiveVisible ? t('Hide') : t('Show')}
        </TooltipContent>
      </Tooltip>
    </div>
  )

  const dateRangeFilter = (
    <LogsFilterField wide>
      <CompactDateTimeRangePicker
        start={filters.startTime}
        end={filters.endTime}
        onChange={({ start, end }) => {
          handleChange('startTime', start)
          handleChange('endTime', end)
        }}
      />
    </LogsFilterField>
  )
  const modelFilter = (
    <LogsFilterField>
      <LogsFilterInput
        placeholder={t('Model Name')}
        value={filters.model || ''}
        onChange={(e) => handleChange('model', e.target.value)}
        onKeyDown={handleKeyDown}
      />
    </LogsFilterField>
  )
  const groupFilter = (
    <LogsFilterField>
      <LogsFilterInput
        placeholder={t('Group')}
        type={sensitiveType}
        value={filters.group || ''}
        onChange={(e) => handleChange('group', e.target.value)}
        onKeyDown={handleKeyDown}
      />
    </LogsFilterField>
  )
  const typeFilter = (
    <LogFilterSelect
      label={t('Log Type')}
      items={logTypeItems}
      value={logType}
      onChange={(value) =>
        setLogType(isLogTypeValue(value) ? value : LOG_TYPE_ALL_VALUE)
      }
    />
  )
  const clientFilter = (
    <LogFilterSelect
      label={t('usageLogs.client')}
      items={clientItems}
      value={filters.requestClient ?? ''}
      onChange={(value) => handleChange('requestClient', value || undefined)}
    />
  )
  const advancedFilters = (
    <>
      <LogsFilterField>
        <LogsFilterInput
          placeholder={t('Token Name')}
          type={sensitiveType}
          value={filters.token || ''}
          onChange={(e) => handleChange('token', e.target.value)}
          onKeyDown={handleKeyDown}
        />
      </LogsFilterField>
      {isAdmin && (
        <LogsFilterField>
          <LogsFilterInput
            placeholder={t('Username')}
            type={sensitiveType}
            value={filters.username || ''}
            onChange={(e) => handleChange('username', e.target.value)}
            onKeyDown={handleKeyDown}
          />
        </LogsFilterField>
      )}
      {isAdmin && (
        <LogsFilterField>
          <LogsFilterInput
            placeholder={t('Channel ID')}
            value={filters.channel || ''}
            onChange={(e) => handleChange('channel', e.target.value)}
            onKeyDown={handleKeyDown}
          />
        </LogsFilterField>
      )}
      <LogsFilterField>
        <LogsFilterInput
          placeholder={t('Request ID')}
          value={filters.requestId || ''}
          onChange={(e) => handleChange('requestId', e.target.value)}
          onKeyDown={handleKeyDown}
        />
      </LogsFilterField>
      <LogsFilterField>
        <LogsFilterInput
          placeholder={t('Upstream Request ID')}
          value={filters.upstreamRequestId || ''}
          onChange={(e) => handleChange('upstreamRequestId', e.target.value)}
          onKeyDown={handleKeyDown}
        />
      </LogsFilterField>
      <LogsFilterField>
        <LogsFilterInput
          placeholder={t('Session Key')}
          value={filters.sessionKey || ''}
          onChange={(e) => handleChange('sessionKey', e.target.value)}
          onKeyDown={handleKeyDown}
        />
      </LogsFilterField>
    </>
  )

  return (
    <LogsFilterToolbar
      table={props.table}
      actions={
        <>
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  type='button'
                  variant={autoRefresh ? 'default' : 'outline'}
                  onClick={() => {
                    if (!autoRefresh) markManualRefresh()
                    setAutoRefresh(!autoRefresh)
                  }}
                  aria-pressed={autoRefresh}
                >
                  <RefreshCw
                    data-icon='inline-start'
                    className={cn(autoRefresh && 'motion-safe:animate-spin')}
                    aria-hidden='true'
                  />
                  {t('Auto refresh')}
                </Button>
              }
            />
            <TooltipContent>
              {autoRefresh ? t('Auto refresh is on') : t('Auto refresh is off')}
            </TooltipContent>
          </Tooltip>
          {props.actions}
        </>
      }
      stats={statsBar}
      primaryFilters={
        <>
          {dateRangeFilter}
          {modelFilter}
          {groupFilter}
          {typeFilter}
          {clientFilter}
        </>
      }
      advancedFilters={advancedFilters}
      mobilePinnedFilters={dateRangeFilter}
      mobileFilters={
        <>
          {modelFilter}
          {groupFilter}
          {typeFilter}
          {clientFilter}
          {advancedFilters}
        </>
      }
      mobileFilterCount={filterCount}
      hasAdvancedActiveFilters={expandedFilterCount > 0}
      advancedFilterCount={expandedFilterCount}
      hasActiveFilters={filterCount > 0}
      onSearch={handleApply}
      searchLoading={searching}
      onReset={handleReset}
    />
  )
}
