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
export type UsageWindow = {
  window_id?: string
  utilization: number | null
  utilization_unknown?: boolean
  resets_at: string
  remaining_seconds: number
  window_stats: {
    requests?: number | null
    tokens: number
    cost: number
    standard_cost: number
    cost_without_long_context?: number
  } | null
}

export type AccountUsageStatus =
  | 'normal'
  | 'active'
  | 'rate_limited'
  | 'limited'
  | 'cooldown'
  | 'exhausted'
  | 'overloaded'
  | 'paused'
  | 'disabled'
  | 'expired'
  | 'error'
  | 'unavailable'
  | (string & {})

export type UsageAccount = {
  id: number
  account_id: number
  name?: string
  groups: string[]
  fetched_at: number
  last_error: string
  available: boolean
  quota_percent?: number
  /** Full in admin inventory, masked in admin group details, absent in public metrics. */
  email?: string | null
  /** Subscription tier, e.g. "pro200", "pro100", "pro500", "plus". */
  subscription_tier?: string | null
  /** Operational status, e.g. "normal", "rate_limited", "error", "expired". */
  status?: AccountUsageStatus | null
  /** Subscription expiration time (ISO string or Unix timestamp in seconds/ms). */
  subscription_expires_at?: string | number | null
  usage: {
    updated_at: string
    five_hour: UsageWindow | null
    seven_day: UsageWindow | null
  } | null
}

export type UsageProvider = {
  id: number
  name: string
  last_sync_error: string
  base_url: string
  interval_minutes: number
  last_polled_at: number
  accounts: UsageAccount[]
}

export type UsageProviderInput = {
  name: string
  base_url: string
  access_token: string
  refresh_token: string
  interval_minutes: number
}

export type GroupUsageAccount = UsageAccount & { base_url?: string }
