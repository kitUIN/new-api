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
import { queryOptions } from '@tanstack/react-query'
import {
  useSystemConfigStore,
  type CurrencyConfig,
  type CurrencyDisplayType,
  type SystemConfig,
  DEFAULT_CURRENCY_CONFIG,
} from '@/stores/system-config-store'
import { DEFAULT_SYSTEM_NAME, DEFAULT_LOGO } from '@/lib/constants'
import { applyFaviconToDom } from '@/lib/dom-utils'
import type { SystemStatus } from '@/features/auth/types'
import { getStatus } from './api'

interface StatusFields {
  system_name?: string
  logo?: string
  footer_html?: string
  demo_site_enabled?: boolean
  display_token_stat_enabled?: boolean
  display_in_currency?: boolean
  quota_display_type?: CurrencyDisplayType
  usd_exchange_rate?: number
  custom_currency_symbol?: string
  custom_currency_exchange_rate?: number
}

function toNumber(value: unknown, fallback: number): number {
  if (typeof value === 'number' && !Number.isNaN(value)) return value
  if (typeof value === 'string') {
    const parsed = Number(value)
    if (!Number.isNaN(parsed)) return parsed
  }
  return fallback
}

/**
 * Map `/api/status` response data to our persisted system config structure
 */
export function mapStatusDataToConfig(
  data: StatusFields | undefined
): Partial<SystemConfig> {
  if (!data) return {}

  const quotaDisplayType =
    (data.quota_display_type as CurrencyDisplayType | undefined) ??
    DEFAULT_CURRENCY_CONFIG.quotaDisplayType

  const currency: CurrencyConfig = {
    displayInCurrency:
      data.display_in_currency ?? DEFAULT_CURRENCY_CONFIG.displayInCurrency,
    quotaDisplayType,
    usdExchangeRate: toNumber(
      data.usd_exchange_rate,
      DEFAULT_CURRENCY_CONFIG.usdExchangeRate
    ),
    customCurrencySymbol:
      data.custom_currency_symbol?.trim() ||
      DEFAULT_CURRENCY_CONFIG.customCurrencySymbol,
    customCurrencyExchangeRate: toNumber(
      data.custom_currency_exchange_rate,
      DEFAULT_CURRENCY_CONFIG.customCurrencyExchangeRate
    ),
  }

  return {
    systemName: data.system_name || DEFAULT_SYSTEM_NAME,
    logo: data.logo || DEFAULT_LOGO,
    footerHtml: data.footer_html,
    demoSiteEnabled: data.demo_site_enabled,
    displayTokenStatEnabled: data.display_token_stat_enabled,
    currency,
  }
}

export function getCachedStatus(): SystemStatus | undefined {
  try {
    if (typeof window === 'undefined') return
    const saved = window.localStorage.getItem('status')
    return saved ? JSON.parse(saved) : undefined
  } catch {
    return undefined
  }
}

export function applyBranding(status: SystemStatus | undefined) {
  if (typeof document === 'undefined') return
  if (status?.system_name) {
    document.title = status.system_name
    document
      .querySelector('meta[name="title"]')
      ?.setAttribute('content', status.system_name)
  }
  if (status?.logo) applyFaviconToDom(status.logo)
}

export const statusQueryOptions = queryOptions({
  queryKey: ['status'],
  queryFn: async () => {
    const status = await getStatus()
    const config = mapStatusDataToConfig(status)
    useSystemConfigStore.getState().setConfig(config)
    applyBranding(status)
    try {
      window.localStorage.setItem('status', JSON.stringify(status))
    } catch {
      // The in-memory snapshot still works without storage.
    }
    return status as SystemStatus
  },
  staleTime: 5 * 60_000,
  gcTime: 30 * 60_000,
  retry: false,
  meta: { background: true },
})
