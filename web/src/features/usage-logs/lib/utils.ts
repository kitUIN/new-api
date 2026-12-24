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
/**
 * Utility functions for usage logs feature
 */
import type { TFunction } from 'i18next'
import {
  getAllLogs,
  getUserLogs,
  getAllMidjourneyLogs,
  getUserMidjourneyLogs,
  getAllTaskLogs,
  getUserTaskLogs,
} from '../api'
import {
  LOG_TYPES,
  LOG_TYPE_COMPACTION_VALUE,
  DISPLAYABLE_LOG_TYPES,
  TIMING_LOG_TYPES,
} from '../constants'
import type {
  GetLogsParams,
  GetLogStatsParams,
  GetLogsResponse,
  FetchLogsConfig,
  GetMidjourneyLogsParams,
  GetTaskLogsParams,
  ChannelAffinityInfo,
  LogOtherData,
  UsageLog,
} from '../types'

// ============================================================================
// Type Checkers & Utilities
// ============================================================================

/**
 * Check if log type is displayable (has detailed info)
 */
export function isDisplayableLogType(type: number): boolean {
  return (DISPLAYABLE_LOG_TYPES as readonly number[]).includes(type)
}

/**
 * Check if log type shows timing info
 */
export function isTimingLogType(type: number): boolean {
  return (TIMING_LOG_TYPES as readonly number[]).includes(type)
}

export function getLogCompactionLabel(
  other: LogOtherData | null,
  t: (key: string) => string
): string {
  if (other?.native_compaction_v2 === true) return t('usageLogs.compactionV2')
  // The dedicated endpoint is also identifiable in logs predating the V2 flag.
  if (other?.request_path === '/v1/responses/compact')
    return t('usageLogs.compaction')
  return ''
}

export function getLogRequestModeLabel(
  isStream: boolean | undefined,
  other: LogOtherData | null | undefined,
  t: TFunction
): string {
  if (other?.ws) {
    return other.ws_warmup ? t('usageLogs.warmup') : 'WS'
  }
  return isStream ? t('Stream') : t('Non-stream')
}

/**
 * Get log type configuration by type number
 */
export function getLogTypeConfig(type: number, status?: UsageLog['status']) {
  const config = LOG_TYPES.find((entry) => entry.value === type) || LOG_TYPES[0]
  switch (status) {
    case 'rate_limited':
      return { ...config, label: 'Rate Limited', color: 'warning' }
    case 'user_interrupted':
      return { ...config, label: 'usageLogs.userInterrupted', color: 'neutral' }
    case 'stream_interrupted':
      return {
        ...config,
        label: 'usageLogs.streamInterrupted',
        color: 'neutral',
      }
    case 'interrupted':
      return { ...config, label: 'usageLogs.interrupted', color: 'neutral' }
    default:
      return config
  }
}

/**
 * Check if log uses per-call billing
 */
export function isPerCallBilling(modelPrice?: number): boolean {
  return (modelPrice ?? 0) > 0
}

/**
 * Get default time range (today 00:00:00 to tomorrow 00:00:00)
 */
export function getDefaultTimeRange(): { start: Date; end: Date } {
  const now = new Date()
  const start = new Date(now)
  start.setHours(0, 0, 0, 0)
  const end = new Date(start)
  end.setDate(start.getDate() + 1)

  return { start, end }
}

/**
 * Convert milliseconds timestamp to seconds for API
 */
function timestampToSeconds(ms: number): number {
  return Math.floor(ms / 1000)
}

export function getLogUpstreamAccountLabel(
  account: UsageLog['upstream_account'],
  sensitiveVisible: boolean
): string {
  if (!account) return ''
  if (!sensitiveVisible) return '••••'
  return account.name?.trim() || `#${account.account_id}`
}

export function getLogUserName(user: {
  display_name?: string
  username?: string
  user_id?: number
}): string {
  return (
    user.display_name?.trim() ||
    user.username?.trim() ||
    (user.user_id ? `#${user.user_id}` : '')
  )
}

export function buildTodayUserStatsParams(userId: number): GetLogStatsParams {
  const { start, end } = getDefaultTimeRange()
  return {
    user_id: userId,
    start_timestamp: timestampToSeconds(start.getTime()),
    // The log API uses an inclusive upper bound.
    end_timestamp: timestampToSeconds(end.getTime()) - 1,
  }
}

/**
 * Build query parameters from filters
 */
export function buildQueryParams(
  params: Record<string, unknown>
): URLSearchParams {
  const queryParams = new URLSearchParams()

  Object.entries(params).forEach(([key, value]) => {
    // Keep 0 as a valid value, only filter out undefined, null, and empty string
    if (value !== undefined && value !== null && value !== '') {
      queryParams.append(key, String(value))
    }
  })

  return queryParams
}

export function formatChannelAffinitySessionKey(value?: string): string {
  const key = String(value || '').trim()
  if (!key) return ''
  if (key.includes('...') || key.length <= 8) return key
  return `${key.slice(0, 4)}...${key.slice(-4)}`
}

export function getChannelAffinitySessionKey(
  affinity?: ChannelAffinityInfo | null
): string {
  return String(
    affinity?.key_value || affinity?.key_hint || affinity?.key_fp || ''
  ).trim()
}

export function getUsageLogSessionKeyInfo(
  sessionKey?: ChannelAffinityInfo | null,
  affinity?: ChannelAffinityInfo | null
): ChannelAffinityInfo | null {
  return sessionKey || affinity || null
}

/**
 * Build time range parameters with default values
 * Shared logic for all log types
 */
function buildTimeRangeParams(
  searchParams: Record<string, unknown>,
  useMilliseconds: boolean
): { start_timestamp?: number; end_timestamp?: number } {
  const hasTimeParams = searchParams.startTime ?? searchParams.endTime
  const defaultTimeRange = !hasTimeParams ? getDefaultTimeRange() : null

  const convertTimestamp = (timestamp: number) =>
    useMilliseconds ? timestamp : timestampToSeconds(timestamp)

  const getTimestamp = (paramTime?: unknown, defaultTime?: Date) => {
    const time = (paramTime as number) || defaultTime?.getTime()
    return time ? convertTimestamp(time) : undefined
  }

  return {
    start_timestamp: getTimestamp(
      searchParams.startTime,
      defaultTimeRange?.start
    ),
    end_timestamp: getTimestamp(searchParams.endTime, defaultTimeRange?.end),
  }
}

/**
 * Build base parameters with time range (for drawing and task logs)
 * @param useMilliseconds - Whether to use millisecond timestamps (true for drawing logs, false for task logs)
 */
export function buildBaseParams(config: {
  page: number
  pageSize: number
  searchParams: Record<string, unknown>
  useMilliseconds?: boolean
}): {
  p: number
  page_size: number
  channel_id?: string
  start_timestamp?: number
  end_timestamp?: number
} {
  const { page, pageSize, searchParams, useMilliseconds = false } = config

  return {
    p: page,
    page_size: pageSize,
    ...(searchParams.channel
      ? {
          channel_id: String(searchParams.channel),
        }
      : {}),
    ...buildTimeRangeParams(searchParams, useMilliseconds),
  }
}

/**
 * Build API params from search params and column filters (for common logs)
 */
export function buildApiParams(config: {
  page: number
  pageSize: number
  searchParams: Record<string, unknown>
  columnFilters?: Array<{ id: string; value: unknown }>
  isAdmin: boolean
}): GetLogsParams {
  const { page, pageSize, searchParams, columnFilters = [], isAdmin } = config

  let selectedType = searchParams.type

  // Build base params from search params
  const params: GetLogsParams = {
    p: page,
    page_size: pageSize,
    ...(searchParams.model ? { model_name: String(searchParams.model) } : {}),
    ...(searchParams.token ? { token_name: String(searchParams.token) } : {}),
    ...(searchParams.group ? { group: String(searchParams.group) } : {}),
    ...(searchParams.requestClient
      ? { request_client: String(searchParams.requestClient) }
      : {}),
    ...(isAdmin && searchParams.channel
      ? { channel: Number(searchParams.channel) || 0 }
      : {}),
    ...(isAdmin && searchParams.userId
      ? { user_id: Number(searchParams.userId) }
      : {}),
    ...(isAdmin && !searchParams.userId && searchParams.username
      ? { username: String(searchParams.username) }
      : {}),
    ...(searchParams.requestId
      ? { request_id: String(searchParams.requestId) }
      : {}),
    ...(searchParams.upstreamRequestId
      ? { upstream_request_id: String(searchParams.upstreamRequestId) }
      : {}),
    ...(searchParams.sessionKey
      ? { channel_affinity_key: String(searchParams.sessionKey) }
      : {}),
    ...buildTimeRangeParams(searchParams, false),
  }

  // Override with column filters if present
  if (columnFilters.length > 0) {
    columnFilters.forEach(({ id, value }) => {
      if (value === undefined || value === null || value === '') return

      switch (id) {
        case 'type':
          selectedType = value
          break
        case 'model_name':
          params.model_name = String(value)
          break
        case 'token_name':
          params.token_name = String(value)
          break
        case 'group':
          params.group = String(value)
          break
        case 'channel':
          if (isAdmin) params.channel = Number(value) || 0
          break
        case 'session_key':
          params.channel_affinity_key = String(value)
          break
      }
    })
  }

  if (Array.isArray(selectedType)) {
    selectedType = selectedType.length === 1 ? selectedType[0] : undefined
  }
  if (selectedType === LOG_TYPE_COMPACTION_VALUE) {
    params.compaction = true
  } else if (
    typeof selectedType === 'number' ||
    (typeof selectedType === 'string' && selectedType !== '')
  ) {
    const type = Number(selectedType)
    if (Number.isFinite(type)) params.type = type
  }
  return params
}

// ============================================================================
// Data Fetching
// ============================================================================

/**
 * Fetch logs based on category type
 */
export async function fetchLogsByCategory(
  config: FetchLogsConfig
): Promise<GetLogsResponse> {
  const { logCategory, isAdmin, page, pageSize, searchParams, columnFilters } =
    config

  if (logCategory === 'common') {
    const params = buildApiParams({
      page,
      pageSize,
      searchParams,
      columnFilters,
      isAdmin,
    })
    if (config.beforeID) params.before_id = config.beforeID
    if (config.skipTotal) params.skip_total = true
    return isAdmin ? await getAllLogs(params) : await getUserLogs(params)
  }

  // For drawing and task logs
  const baseParams = buildBaseParams({
    page,
    pageSize,
    searchParams,
    useMilliseconds: logCategory === 'drawing',
  })

  const paramsWithFilter = {
    ...baseParams,
    ...(logCategory === 'drawing'
      ? { mj_id: searchParams.filter as string | undefined }
      : {}),
    ...(logCategory === 'task'
      ? { task_id: searchParams.filter as string | undefined }
      : {}),
  }

  if (logCategory === 'drawing') {
    return isAdmin
      ? await getAllMidjourneyLogs(paramsWithFilter as GetMidjourneyLogsParams)
      : await getUserMidjourneyLogs(paramsWithFilter as GetMidjourneyLogsParams)
  }

  // task logs
  return isAdmin
    ? await getAllTaskLogs(paramsWithFilter as GetTaskLogsParams)
    : await getUserTaskLogs(paramsWithFilter as GetTaskLogsParams)
}
