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
import Decimal from 'decimal.js-light'
import { EXCLUDED_GROUPS, FILTER_ALL } from '../constants'
import type { PricingMember, PricingModel } from '../types'

export type PriceRange = { min: number; max: number }

export type GroupPriceRow = PricingMember & {
  root: string
  memberIndex?: number
  multiplier: number
}

// Match GroupRatioInfo.WithSubscriptionRatio without rounding a binary float
// just above an exact thousandth (e.g. 0.1 * 3) up a second time.
function getBillingGroupRatio(ratio: number, subscription = 1): number {
  if (subscription === 1) return ratio
  return new Decimal(ratio)
    .times(subscription)
    .toDecimalPlaces(3, Decimal.ROUND_CEIL)
    .toNumber()
}

export function getGroupPriceRows(
  model: PricingModel,
  group: string
): GroupPriceRow[] {
  const members = model.combination_prices?.[group]
  if (members?.length) {
    return members.map((member, index) => ({
      ...member,
      root: group,
      memberIndex: index + 1,
      multiplier: getBillingGroupRatio(
        member.ratio,
        member.subscription_model_ratio
      ),
    }))
  }

  const ratio = model.group_ratio?.[group] ?? 1
  const subscription = model.subscription_model_ratios?.[group]
  return [
    {
      group,
      root: group,
      ratio,
      timed_ratio: model.group_timed_ratio?.[group],
      subscription_model_ratio: subscription,
      multiplier: getBillingGroupRatio(ratio, subscription),
    },
  ]
}

export function getDisplayGroups(
  model: PricingModel,
  selectedGroup?: string
): string[] {
  const groups = (model.enable_groups ?? []).filter(
    (g) => !EXCLUDED_GROUPS.includes(g) && g !== FILTER_ALL
  )
  if (selectedGroup && groups.includes(selectedGroup)) return [selectedGroup]
  return groups
}

// All groups compare the lowest available quotes. A specific combination
// instead shows the range, since retries and session affinity can change routes.
export function getDisplayGroupPrice(
  model: PricingModel,
  selectedGroup?: string
): PriceRange & { group?: string; isMinimum: boolean } {
  const groups = getDisplayGroups(model, selectedGroup)
  let min = Infinity
  let max = -Infinity
  let cheapest: string | undefined
  for (const group of groups) {
    for (const row of getGroupPriceRows(model, group)) {
      if (row.multiplier < min) {
        min = row.multiplier
        cheapest = group
      }
      max = Math.max(max, row.multiplier)
    }
  }
  if (!cheapest) return { min: 1, max: 1, isMinimum: false }
  const isMinimum = groups.length > 1 && min !== max
  return { group: cheapest, min, max: isMinimum ? min : max, isMinimum }
}

export function getDisplayGroupRatio(
  model: PricingModel,
  selectedGroup?: string
): number {
  return getDisplayGroupPrice(model, selectedGroup).min
}

export function formatPriceRange(
  ratio: number | PriceRange,
  format: (multiplier: number) => string
): string {
  if (typeof ratio === 'number') return format(ratio)
  const low = format(ratio.min)
  if (ratio.min === ratio.max) return low
  const high = format(ratio.max)
  return low === high ? low : `${low} – ${high}`
}
