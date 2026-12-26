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
  combinedPriceUpdate,
  parsePriceRow,
  type PriceCatalog,
  type TokenPrices,
} from '@/features/system-settings/models/usd-prices'
import type { SystemOptionsResponse } from '@/features/system-settings/types'

export type ModelPrices = {
  token: PriceCatalog
  fixed: Record<string, number>
}

type PricingChange = {
  previousName?: string
  name: string
  token?: TokenPrices
  fixed?: number
}

export function readModelPrices(response: SystemOptionsResponse): ModelPrices {
  if (!response.success) throw new Error(response.message || 'Failed to load')
  function read(key: string) {
    const raw = response.data.find((item) => item.key === key)?.value
    if (!raw) throw new Error('Failed to load')
    const value: unknown = JSON.parse(raw)
    if (!value || typeof value !== 'object' || Array.isArray(value))
      throw new Error('Invalid USD price')
    return value
  }
  return {
    token: read('ModelTokenPrices') as PriceCatalog,
    fixed: read('ModelPrice') as Record<string, number>,
  }
}

export function pricingChange(
  values: {
    model_name: string
    pricingMode: 'per-token' | 'per-request'
    price?: string
    pricing: Record<string, string>
  },
  previousName?: string
): PricingChange {
  const change: PricingChange = { name: values.model_name, previousName }
  if (values.pricingMode === 'per-token') {
    change.token = parsePriceRow(values.pricing)
  } else if (values.price?.trim()) {
    const fixed = Number(values.price)
    if (!Number.isFinite(fixed) || fixed < 0)
      throw new Error('Invalid USD price')
    change.fixed = fixed
  }
  return change
}

// Merge a single model into a fresh catalog. Send price mode switches atomically.
export function modelPriceUpdate(prices: ModelPrices, change: PricingChange) {
  // Adding metadata alone must preserve existing catalog prices for that name.
  if (!change.previousName && !change.token && change.fixed == null) return null
  const token: PriceCatalog = { ...prices.token }
  const fixed: Record<string, number> = { ...prices.fixed }
  if (change.previousName && change.previousName !== change.name) {
    delete token[change.previousName]
    delete fixed[change.previousName]
  }
  if (change.token) token[change.name] = change.token
  else delete token[change.name]
  if (change.fixed != null) fixed[change.name] = change.fixed
  else delete fixed[change.name]
  const tokens = JSON.stringify(token)
  const perCall = JSON.stringify(fixed)
  if (
    tokens === JSON.stringify(prices.token) &&
    perCall === JSON.stringify(prices.fixed)
  )
    return null
  return combinedPriceUpdate(tokens, perCall)
}

export async function saveModelChanges(input: {
  pricingOnly: boolean
  saveMetadata: () => Promise<void>
  savePrices: () => Promise<void>
}) {
  if (!input.pricingOnly) await input.saveMetadata()
  try {
    await input.savePrices()
    return { pricingPending: false } as const
  } catch (error) {
    return { pricingPending: true, error } as const
  }
}
