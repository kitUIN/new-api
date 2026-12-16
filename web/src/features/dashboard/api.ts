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
import { api } from '@/lib/api'
import type {
  BreakdownQuotaDataItem,
  GroupQuotaUserItem,
  QuotaDataItem,
  UpstreamWindowStat,
  UptimeGroupResult,
  UsageStatsScope,
} from './types'

// ============================================================================
// Dashboard APIs
// ============================================================================

// ----------------------------------------------------------------------------
// Quota & Usage Data
// ----------------------------------------------------------------------------

export type WindowQuery = {
  start_timestamp: number
  end_timestamp: number
  username?: string
  keyword?: string
}

type WindowPage = {
  items: UpstreamWindowStat[]
  page: number
  page_size: number
  total: number
}

export async function getUpstreamWindowStats(
  params: WindowQuery & { p: number; page_size: number },
  signal: AbortSignal
): Promise<WindowPage> {
  // React Query owns cancellation and retries, including superseded searches.
  const config = {
    params,
    signal,
    disableDuplicate: true,
    skipErrorHandler: true,
  }
  const { data } = await api.get<{
    success: boolean
    message: string
    data: WindowPage
  }>('/api/data/seven_day_windows', config)
  if (!data.success) throw new Error(data.message)
  return data.data
}

// Get user quota data within a time range
// Admin users get all users' data by default (matching classic frontend behavior)
export async function getUserQuotaDates(
  params: {
    start_timestamp: number
    end_timestamp: number
    default_time?: string
    username?: string
  },
  isAdmin = false
) {
  const endpoint = isAdmin ? '/api/data' : '/api/data/self'
  const res = await api.get<{ success: boolean; data: QuotaDataItem[] }>(
    endpoint,
    { params }
  )
  return res.data
}

// ----------------------------------------------------------------------------
// System Monitoring
// ----------------------------------------------------------------------------

export async function getUserQuotaDataByUsers(params: {
  start_timestamp: number
  end_timestamp: number
}) {
  const res = await api.get<{ success: boolean; data: QuotaDataItem[] }>(
    '/api/data/users',
    { params }
  )
  return res.data
}

type StatsTimeRange = { start_timestamp: number; end_timestamp: number }

async function getStatsRows<T>(
  endpoint: string,
  params: StatsTimeRange,
  signal: AbortSignal
): Promise<T[]> {
  // React Query cancels superseded time ranges and breakdowns.
  const config = {
    params,
    signal,
    disableDuplicate: true,
    skipErrorHandler: true,
  }
  const { data } = await api.get<{
    success: boolean
    message: string
    data: T[]
  }>(endpoint, config)
  if (!data.success) throw new Error(data.message)
  return data.data
}

export function getQuotaBreakdown(
  scope: UsageStatsScope | 'self/groups',
  params: StatsTimeRange & {
    user_id?: number
    dimension?: 'model' | 'user'
    performance?: boolean
  },
  signal: AbortSignal
) {
  return getStatsRows<BreakdownQuotaDataItem>(
    `/api/data/${scope}`,
    params,
    signal
  )
}

export function getQuotaUsers(
  scope: UsageStatsScope,
  params: StatsTimeRange,
  signal: AbortSignal
) {
  const endpoint =
    scope === 'channels' ? '/api/data/channel_users' : '/api/data/group_users'
  return getStatsRows<GroupQuotaUserItem>(endpoint, params, signal)
}

// Get uptime monitoring status for all services
export async function getUptimeStatus() {
  const res = await api.get<{ success: boolean; data: UptimeGroupResult[] }>(
    '/api/uptime/status'
  )
  return res.data
}
