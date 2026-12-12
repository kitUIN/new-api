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
import {
  startOfMonth,
  startOfWeek,
  subDays,
  subMonths,
  subSeconds,
} from 'date-fns'
import {
  getEndOfDay,
  getRollingDateRange,
  getStartOfDay,
  type TimeGranularity,
} from '@/lib/time'
import {
  type STATS_PERIODS,
  DASHBOARD_CHART_PREFERENCES_STORAGE_KEY,
  DEFAULT_DASHBOARD_CHART_PREFERENCES,
  EMPTY_DASHBOARD_FILTERS,
  TIME_GRANULARITY_STORAGE_KEY,
  TIME_RANGE_PRESETS,
  TIME_RANGE_BY_GRANULARITY,
} from '@/features/dashboard/constants'
import type {
  ConsumptionDistributionChartType,
  DashboardChartPreferences,
  DashboardFilters,
  GroupQuotaUserItem,
  ModelAnalyticsChartTab,
} from '@/features/dashboard/types'

function isTimeGranularity(value: unknown): value is TimeGranularity {
  return value === 'hour' || value === 'day' || value === 'week'
}

function isConsumptionDistributionChartType(
  value: unknown
): value is ConsumptionDistributionChartType {
  return value === 'bar' || value === 'area'
}

function isModelAnalyticsChartTab(
  value: unknown
): value is ModelAnalyticsChartTab {
  return value === 'trend' || value === 'proportion' || value === 'top'
}

function isTimeRangePresetDays(value: unknown): value is number {
  return TIME_RANGE_PRESETS.some((preset) => preset.days === value)
}

export function cleanFilters<T extends Record<string, unknown>>(
  filters: T
): Partial<T> {
  const cleaned: Partial<T> = {}
  for (const [key, value] of Object.entries(filters)) {
    if (value === undefined || value === null) continue
    if (typeof value === 'string') {
      const trimmed = value.trim()
      if (trimmed) cleaned[key as keyof T] = trimmed as T[keyof T]
      continue
    }
    cleaned[key as keyof T] = value as T[keyof T]
  }
  return cleaned
}

export function getSavedGranularity(
  override?: TimeGranularity
): TimeGranularity {
  if (override) return override
  return getSavedChartPreferences().defaultTimeGranularity
}

export function getUserTrendGranularity(): TimeGranularity {
  const saved =
    typeof window !== 'undefined' &&
    localStorage.getItem(TIME_GRANULARITY_STORAGE_KEY)
  return isTimeGranularity(saved) ? saved : getSavedGranularity()
}

export function saveUserTrendGranularity(granularity: TimeGranularity): void {
  if (typeof window === 'undefined') return
  localStorage.setItem(TIME_GRANULARITY_STORAGE_KEY, granularity)
}

export function getSavedChartPreferences(): DashboardChartPreferences {
  if (typeof window === 'undefined') return DEFAULT_DASHBOARD_CHART_PREFERENCES

  const fallbackPreferences = DEFAULT_DASHBOARD_CHART_PREFERENCES

  try {
    const raw = localStorage.getItem(DASHBOARD_CHART_PREFERENCES_STORAGE_KEY)
    if (!raw) return fallbackPreferences

    const parsed = JSON.parse(raw) as Partial<DashboardChartPreferences>
    return {
      consumptionDistributionChart: isConsumptionDistributionChartType(
        parsed.consumptionDistributionChart
      )
        ? parsed.consumptionDistributionChart
        : fallbackPreferences.consumptionDistributionChart,
      modelAnalyticsChart: isModelAnalyticsChartTab(parsed.modelAnalyticsChart)
        ? parsed.modelAnalyticsChart
        : fallbackPreferences.modelAnalyticsChart,
      defaultTimeRangeDays: isTimeRangePresetDays(parsed.defaultTimeRangeDays)
        ? parsed.defaultTimeRangeDays
        : fallbackPreferences.defaultTimeRangeDays,
      defaultTimeGranularity: isTimeGranularity(parsed.defaultTimeGranularity)
        ? parsed.defaultTimeGranularity
        : fallbackPreferences.defaultTimeGranularity,
    }
  } catch {
    return fallbackPreferences
  }
}

export function saveChartPreferences(
  preferences: DashboardChartPreferences
): void {
  if (typeof window === 'undefined') return
  localStorage.setItem(
    DASHBOARD_CHART_PREFERENCES_STORAGE_KEY,
    JSON.stringify(preferences)
  )
}

export function getDefaultDays(granularity?: TimeGranularity): number {
  if (!granularity) return getSavedChartPreferences().defaultTimeRangeDays
  return TIME_RANGE_BY_GRANULARITY[getSavedGranularity(granularity)]
}

export function getPresetDateRange(days: number): { start: Date; end: Date } {
  if (days === 0) {
    const end = new Date()
    return {
      start: getStartOfDay(end),
      end,
    }
  }

  if (days === -1) {
    const yesterday = new Date()
    yesterday.setDate(yesterday.getDate() - 1)
    return {
      start: getStartOfDay(yesterday),
      end: getEndOfDay(yesterday),
    }
  }

  return getRollingDateRange(days)
}

export function toUnixTimeRange(range: { start: Date; end: Date }): {
  start_timestamp: number
  end_timestamp: number
} {
  return {
    start_timestamp: Math.floor(range.start.getTime() / 1000),
    end_timestamp: Math.floor(range.end.getTime() / 1000),
  }
}

type StatsPeriod = (typeof STATS_PERIODS)[number]['value']

export interface StatsFilters {
  period: StatsPeriod
  timeRange: ReturnType<typeof toUnixTimeRange>
  customRange: { start: Date; end: Date }
  user?: GroupQuotaUserItem
}

export function getStatsTimeRange(
  period: Exclude<StatsPeriod, 'custom'>,
  now = new Date()
): StatsFilters['timeRange'] {
  const today = getStartOfDay(now)
  const week = startOfWeek(now, { weekStartsOn: 1 })
  const month = startOfMonth(now)
  // Both quota endpoints include the final second of the range.
  switch (period) {
    case 'all':
      return toUnixTimeRange({ start: new Date(0), end: now })
    case 'today':
      return toUnixTimeRange({ start: today, end: now })
    case 'yesterday':
      return toUnixTimeRange({
        start: subDays(today, 1),
        end: subSeconds(today, 1),
      })
    case 'week':
      return toUnixTimeRange({ start: week, end: now })
    case 'last_week':
      return toUnixTimeRange({
        start: subDays(week, 7),
        end: subSeconds(week, 1),
      })
    case 'month':
      return toUnixTimeRange({ start: month, end: now })
    case 'last_month':
      return toUnixTimeRange({
        start: subMonths(month, 1),
        end: subSeconds(month, 1),
      })
  }
}

export function buildDefaultDashboardFilters(
  preferences: DashboardChartPreferences = getSavedChartPreferences()
): DashboardFilters {
  const { start, end } = getPresetDateRange(preferences.defaultTimeRangeDays)
  return {
    ...EMPTY_DASHBOARD_FILTERS,
    start_timestamp: start,
    end_timestamp: end,
    time_granularity: preferences.defaultTimeGranularity,
  }
}

export function buildQueryParams(
  timeRange: { start_timestamp: number; end_timestamp: number },
  filters?: { time_granularity?: TimeGranularity; username?: string }
): {
  start_timestamp: number
  end_timestamp: number
  default_time: string
  username?: string
} {
  return {
    ...timeRange,
    default_time: getSavedGranularity(filters?.time_granularity),
    ...(filters?.username && { username: filters.username }),
  }
}
