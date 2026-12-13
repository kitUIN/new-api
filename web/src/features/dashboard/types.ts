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
import type { TimeGranularity } from '@/lib/time'
import type { UsageWindow } from '@/features/upstream-usage/types'

export interface UpstreamWindowStat {
  window_key: string
  base_url: string
  provider_name?: string
  account_id: number
  local_account_id?: number
  account_name?: string
  email?: string
  window_id: string
  status: 'current' | 'historical' | 'stale' | 'unmatched'
  requests: number
  prompt_tokens: number
  completion_tokens: number
  quota: number
  first_call: number
  last_call: number
  started_at?: number
  resets_at?: number
  first_seen_at?: number
  fetched_at?: number
  snapshot?: UsageWindow
}

// ============================================================================
// Quota & Usage Data Types
// ============================================================================

export interface QuotaDataItem {
  id?: number
  user_id?: number
  username?: string
  display_name?: string
  qq_id?: string
  model_name?: string
  group?: string
  created_at: number
  token_used?: number
  prompt_tokens?: number
  completion_tokens?: number
  cache_read_tokens?: number
  cache_write_tokens?: number
  count?: number
  quota?: number
  perf_request_count?: number
  latency_count?: number
  total_latency_ms?: number
  total_ttft_ms?: number
  ttft_count?: number
  perf_completion_tokens?: number
  total_tps_latency_ms?: number
  avg_ttft_ms?: number
  avg_latency_ms?: number
  avg_tps?: number
}

export interface GroupQuotaDataItem {
  is_combination_group?: boolean
  member_groups?: string[]
  user_id?: number
  username?: string
  display_name?: string
  qq_id?: string
  group?: string
  model_name?: string
  token_used?: number
  prompt_tokens?: number
  completion_tokens?: number
  cache_read_tokens?: number
  cache_write_tokens?: number
  count?: number
  quota?: number
  perf_request_count?: number
  latency_count?: number
  total_latency_ms?: number
  total_ttft_ms?: number
  ttft_count?: number
  perf_completion_tokens?: number
  total_tps_latency_ms?: number
  avg_ttft_ms?: number
  avg_latency_ms?: number
  avg_tps?: number
}

export interface GroupQuotaUserItem {
  user_id: number
  username: string
  display_name?: string
  qq_id?: string
  quota?: number
}

// ============================================================================
// Uptime Monitoring Types
// ============================================================================

export interface UptimeMonitor {
  name: string
  uptime: number
  status: number
  group?: string
}

export interface UptimeGroupResult {
  categoryName: string
  monitors: UptimeMonitor[]
}

// ============================================================================
// Dashboard Filter Types
// ============================================================================

export interface DashboardFilters {
  start_timestamp?: Date
  end_timestamp?: Date
  time_granularity?: TimeGranularity
  username?: string
}

export type ConsumptionDistributionChartType = 'bar' | 'area'

export type ModelAnalyticsChartTab = 'trend' | 'proportion' | 'top'

export interface DashboardChartPreferences {
  consumptionDistributionChart: ConsumptionDistributionChartType
  modelAnalyticsChart: ModelAnalyticsChartTab
  defaultTimeRangeDays: number
  defaultTimeGranularity: TimeGranularity
}

// ============================================================================
// API Info Types
// ============================================================================

export interface ApiInfoItem {
  url: string
  route: string
  description: string
  color: string
}

export interface PingStatus {
  latency: number | null
  testing: boolean
  error: boolean
}

export type PingStatusMap = Record<string, PingStatus>

// ============================================================================
// Chart Types
// ============================================================================

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type VChartSpec = Record<string, any>

export interface ProcessedChartData {
  spec_pie: VChartSpec
  spec_line: VChartSpec
  spec_area: VChartSpec
  spec_model_line: VChartSpec
  spec_rank_bar: VChartSpec
  totalQuotaDisplay: string
  totalCountDisplay: string
  totalTokensDisplay: string
}

export type UserConsumptionRow = GroupQuotaUserItem & { quota: number }

export interface ProcessedUserChartData {
  users: UserConsumptionRow[]
  ranking: UserConsumptionRow[]
  spec_user_trend: VChartSpec
}

// ============================================================================
// Announcement Types
// ============================================================================

export interface AnnouncementItem {
  id?: number
  content: string
  publishDate?: string
  type?: 'default' | 'ongoing' | 'success' | 'warning' | 'error'
  extra?: string
}

// ============================================================================
// FAQ Types
// ============================================================================

export interface FAQItem {
  id?: number
  question: string
  answer: string
}
