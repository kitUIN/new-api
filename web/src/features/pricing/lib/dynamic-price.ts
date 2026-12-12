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
import { formatBillingCurrencyFromUSD } from '@/lib/currency'
import { TOKEN_UNIT_DIVISORS } from '../constants'
import type { PricingModel, TokenUnit } from '../types'
import {
  BILLING_PRICING_VARS,
  parseTiersFromExpr,
  splitBillingExprAndRequestRules,
  tryParseRequestRuleExpr,
  type BillingVar,
  type ParsedTier,
} from './billing-expr'
import {
  formatPriceRange,
  getDisplayGroups,
  getGroupPriceRows,
  type PriceRange,
} from './group-price'

type DynamicPriceOptions = {
  tokenUnit: TokenUnit
  showRechargePrice?: boolean
  priceRate?: number
  usdExchangeRate?: number
  groupRatioMultiplier?: number | PriceRange
}

export type DynamicPriceEntry = {
  key: string
  field: string
  label: string
  shortLabel: string
  value: number
  formatted: string
  variable: BillingVar
}

export type DynamicPricingSummary = {
  group?: string
  isMinimum: boolean
  tiers: ParsedTier[]
  tier: ParsedTier | null
  tierCount: number
  hasRequestRules: boolean
  isSpecialExpression: boolean
  rawExpression: string
  entries: DynamicPriceEntry[]
  primaryEntries: DynamicPriceEntry[]
  secondaryEntries: DynamicPriceEntry[]
}

const PRIMARY_DYNAMIC_FIELDS = new Set(['inputPrice', 'outputPrice'])

export function isDynamicPricingModel(model: PricingModel): boolean {
  return model.billing_mode === 'tiered_expr' && Boolean(model.billing_expr)
}

function applyRechargeRate(
  price: number,
  showWithRecharge: boolean,
  priceRate: number,
  usdExchangeRate: number
): number {
  if (!showWithRecharge) return price
  return (price * priceRate) / usdExchangeRate
}

export function formatDynamicUnitPrice(
  valuePerMillionTokens: number,
  options: DynamicPriceOptions
): string {
  const priceRate = options.priceRate ?? 1
  const usdExchangeRate = options.usdExchangeRate ?? 1
  return formatPriceRange(options.groupRatioMultiplier ?? 1, (ratio) => {
    const displayPrice = applyRechargeRate(
      (valuePerMillionTokens * ratio) / TOKEN_UNIT_DIVISORS[options.tokenUnit],
      options.showRechargePrice ?? false,
      priceRate,
      usdExchangeRate
    )
    return formatBillingCurrencyFromUSD(displayPrice, {
      digitsLarge: 4,
      digitsSmall: 6,
      abbreviate: false,
    })
  })
}

export function getDynamicPricingTiers(model: PricingModel): ParsedTier[] {
  if (!isDynamicPricingModel(model)) return []
  const { billingExpr } = splitBillingExprAndRequestRules(
    model.billing_expr || ''
  )
  return parseTiersFromExpr(billingExpr)
}

// Tiers are ordered branches. A matching group-only branch consumes that
// route; a token threshold still leaves later branches reachable.
export function getMemberTiers(
  tiers: ParsedTier[],
  group: string
): ParsedTier[] {
  const applicable: ParsedTier[] = []
  for (const tier of tiers) {
    if (tier.conditions.some((c) => c.var === 'group' && c.value !== group))
      continue
    applicable.push(tier)
    if (tier.conditions.every((c) => c.var === 'group')) break
  }
  return applicable
}

export function getDynamicPreview(model: PricingModel, selectedGroup?: string) {
  const tiers = getDynamicPricingTiers(model)
  const groups = getDisplayGroups(model, selectedGroup)
  const routes = groups.flatMap((group) => getGroupPriceRows(model, group))
  if (!routes.length)
    routes.push({ group: '', root: '', ratio: 1, multiplier: 1 })
  const previews = routes.map((route) => {
    const applicable = getMemberTiers(tiers, route.group)
    const first = applicable[0]
    const price =
      Number(first?.inputPrice || first?.outputPrice) * route.multiplier
    return { route, applicable, price }
  })
  const cheapest = previews.reduce((a, b) =>
    !Number.isFinite(a.price) || b.price < a.price ? b : a
  )
  const isMinimum =
    groups.length > 1 && previews.some((p) => p.price !== cheapest.price)
  return {
    group: cheapest.route.root,
    price: cheapest.price,
    isMinimum,
    tiers,
    previews: groups.length > 1 ? [cheapest] : previews,
  }
}

export function hasDynamicRequestRules(model: PricingModel): boolean {
  if (!isDynamicPricingModel(model)) return false
  const { requestRuleExpr } = splitBillingExprAndRequestRules(
    model.billing_expr || ''
  )
  return Boolean(tryParseRequestRuleExpr(requestRuleExpr || '')?.length)
}

export function getDynamicPriceEntries(
  tier: ParsedTier | null,
  options: DynamicPriceOptions
): DynamicPriceEntry[] {
  if (!tier) return []

  return BILLING_PRICING_VARS.flatMap((variable) => {
    if (!variable.field) return []
    const value = Number(tier[variable.field])
    if (!Number.isFinite(value) || value <= 0) return []

    return [
      {
        key: variable.key,
        field: variable.field,
        label: variable.label,
        shortLabel: variable.shortLabel,
        value,
        formatted: formatDynamicUnitPrice(value, options),
        variable,
      },
    ]
  }).sort((a, b) => {
    const aPrimary = PRIMARY_DYNAMIC_FIELDS.has(a.field)
    const bPrimary = PRIMARY_DYNAMIC_FIELDS.has(b.field)
    if (aPrimary !== bPrimary) return aPrimary ? -1 : 1
    return 0
  })
}

export function getBaseDynamicPricingSummary(
  model: PricingModel,
  options: Omit<DynamicPriceOptions, 'groupRatioMultiplier'>
): DynamicPricingSummary | null {
  if (!isDynamicPricingModel(model)) return null

  const tiers = getDynamicPricingTiers(model)
  // Keep all configured tiers in the table, but never quote a group-only
  // override as the model's base price.
  const tier =
    tiers.find((item) => !item.conditions.some((c) => c.var === 'group')) ??
    null
  const entries = getDynamicPriceEntries(tier, options)
  return buildDynamicPricingSummary(model, tiers, tier, entries)
}

export function getDynamicPricingSummary(
  model: PricingModel,
  options: DynamicPriceOptions & { selectedGroup?: string }
): DynamicPricingSummary | null {
  if (!isDynamicPricingModel(model)) return null

  const preview = getDynamicPreview(model, options.selectedGroup)
  const applicableTiers = new Set<ParsedTier>()
  const prices = new Map<string, PriceRange>()
  const fields: DynamicPriceEntry[] = []
  for (const { route, applicable } of preview.previews) {
    for (const tier of applicable) applicableTiers.add(tier)
    for (const entry of getDynamicPriceEntries(applicable[0], options)) {
      const value = entry.value * route.multiplier
      const range = prices.get(entry.field)
      if (!range) fields.push(entry)
      prices.set(entry.field, {
        min: Math.min(range?.min ?? Infinity, value),
        max: Math.max(range?.max ?? -Infinity, value),
      })
    }
  }
  const entries = fields.map((entry) => ({
    ...entry,
    formatted: formatPriceRange(prices.get(entry.field)!, (price) =>
      formatDynamicUnitPrice(price, { ...options, groupRatioMultiplier: 1 })
    ),
  }))
  const tiers = preview.tiers.filter((tier) => applicableTiers.has(tier))
  return buildDynamicPricingSummary(
    model,
    tiers,
    tiers[0] ?? null,
    entries,
    preview
  )
}

function buildDynamicPricingSummary(
  model: PricingModel,
  tiers: ParsedTier[],
  tier: ParsedTier | null,
  entries: DynamicPriceEntry[],
  quote?: { group: string; isMinimum: boolean }
): DynamicPricingSummary {
  const rawExpression = model.billing_expr || ''

  return {
    group: quote?.group,
    isMinimum: quote?.isMinimum ?? false,
    tiers,
    tier,
    tierCount: tiers.length,
    hasRequestRules: hasDynamicRequestRules(model),
    isSpecialExpression: rawExpression.trim().length > 0 && tiers.length === 0,
    rawExpression,
    entries,
    primaryEntries: entries.filter((entry) =>
      PRIMARY_DYNAMIC_FIELDS.has(entry.field)
    ),
    secondaryEntries: entries.filter(
      (entry) => !PRIMARY_DYNAMIC_FIELDS.has(entry.field)
    ),
  }
}
