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
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'
import type { PricingModel } from '../types'
import {
  getBaseDynamicPricingSummary,
  getDynamicPricingSummary,
} from './dynamic-price'
import { sortModels } from './filters'
import {
  getDisplayGroupPrice,
  getDisplayGroupRatio,
  getGroupPriceRows,
} from './group-price'
import { formatPrice, formatRequestPrice } from './price'

const model = {
  id: 1,
  model_name: 'test-model',
  quota_type: 0,
  token_prices: { input: 2, output: 2 },
  enable_groups: ['0.1', '0.2'],
  group_ratio: {
    '0.1': 0.1,
    '0.2': 0.2,
  },
} satisfies PricingModel

describe('getDisplayGroupRatio', () => {
  test('uses the selected group ratio', () => {
    assert.equal(getDisplayGroupRatio(model, '0.2'), 0.2)
  })

  test('uses the minimum ratio when all groups are selected', () => {
    assert.equal(getDisplayGroupRatio(model, 'all'), 0.1)
    assert.equal(getDisplayGroupRatio(model), 0.1)
  })

  test('uses the default ratio when the selected group has no ratio', () => {
    const modelWithoutRatio = {
      ...model,
      enable_groups: [...model.enable_groups, 'missing'],
    }

    assert.equal(getDisplayGroupRatio(modelWithoutRatio, 'missing'), 1)
  })
})

test('the lowest quote uses the adjusted group without floating-point overcharge', () => {
  const priced = { ...model, subscription_model_ratios: { '0.1': 3 } }
  assert.equal(getDisplayGroupRatio(priced), 0.2)
  assert.equal(getDisplayGroupRatio(priced, '0.1'), 0.3)
})

test('rounds up the subscription-adjusted group before quoting prices', () => {
  const priced = {
    ...model,
    enable_groups: ['normal', 'combo', 'untouched'],
    group_ratio: { normal: 0.22, untouched: 0.12345 },
    subscription_model_ratios: { normal: 0.462 },
    combination_prices: {
      combo: [
        { group: 'first', ratio: 0.22, subscription_model_ratio: 0.5 },
        { group: 'second', ratio: 0.22, subscription_model_ratio: 0.46 },
        { group: 'third', ratio: 0.001, subscription_model_ratio: 0.01 },
      ],
    },
  }
  assert.equal(getDisplayGroupRatio(priced, 'normal'), 0.102)
  assert.equal(
    formatPrice(priced, 'input', 'M', false, 1, 1, 'normal'),
    '$0.204'
  )
  assert.equal(getDisplayGroupRatio(priced, 'untouched'), 0.12345)
  assert.deepEqual(
    getGroupPriceRows(priced, 'combo').map((row) => row.multiplier),
    [0.11, 0.102, 0.001]
  )
})

const combined = {
  ...model,
  token_prices: { input: 2, output: 6, cache_read: 0.2 },
  enable_groups: ['normal', 'combo'],
  group_ratio: { normal: 2, combo: 99 },
  subscription_model_ratios: { normal: 0.5, combo: 99 },
  combination_prices: {
    combo: [
      { group: 'first', ratio: 2, subscription_model_ratio: 1.5 },
      { group: '', ratio: 0.5, subscription_model_ratio: 0 },
    ],
  },
} satisfies PricingModel

test('combination routes use only their own group and model multipliers in route order', () => {
  assert.deepEqual(
    getGroupPriceRows(combined, 'combo').map((row) => row.multiplier),
    [3, 0]
  )
  assert.deepEqual(getDisplayGroupPrice(combined), {
    group: 'combo',
    min: 0,
    max: 0,
    isMinimum: true,
  })
  assert.deepEqual(getDisplayGroupPrice(combined, 'combo'), {
    group: 'combo',
    min: 0,
    max: 3,
    isMinimum: false,
  })
  assert.equal(getDisplayGroupRatio(combined, 'normal'), 1)
  assert.equal(formatPrice(combined, 'input', 'M', false, 1, 1, 'normal'), '$2')
})

test('the same range applies to input, output, cache and fixed prices, including recharge conversion', () => {
  const single = { ...combined, enable_groups: ['combo'] }
  assert.equal(formatPrice(single, 'input', 'M'), '$0 – $6')
  assert.equal(formatPrice(single, 'output', 'K'), '$0 – $0.018')
  assert.equal(formatPrice(single, 'cache', 'M'), '$0 – $0.6')
  const fixed = { ...single, quota_type: 1, model_price: 0.1 }
  assert.equal(formatRequestPrice(fixed, true, 2, 4), '$0 – $0.15')
  assert.equal(formatRequestPrice({ ...fixed, model_price: 0 }), '$0')
})

test('tier prices and sorting use the selected effective price, not the combination root', () => {
  const tiered = {
    ...combined,
    billing_mode: 'tiered_expr',
    billing_expr: 'tier("base", p * 2 + c * 4 + cr * 0.1)',
  }
  const summary = getDynamicPricingSummary(tiered, {
    tokenUnit: 'M',
    selectedGroup: 'combo',
  })
  assert.deepEqual(
    summary?.entries.map((entry) => entry.formatted),
    ['$0 – $6', '$0 – $12', '$0 – $0.3']
  )
  const other = {
    ...model,
    enable_groups: ['combo', 'normal'],
    group_ratio: { combo: 0.5, normal: 0.5 },
  }
  assert.equal(sortModels([other, tiered], 'price-low', 'combo')[0], tiered)
  assert.equal(sortModels([other, tiered], 'price-low', 'normal')[0], other)
  assert.equal(sortModels([other, tiered], 'price-high', 'normal')[0], tiered)
})

test('model details show the configured base tier without applying group or subscription multipliers', () => {
  const tiered = {
    ...combined,
    enable_groups: ['combo'],
    billing_mode: 'tiered_expr',
    billing_expr:
      'group == "first" ? tier("A", p * 10) : tier("base", p * 2 + c * 4 + cr * 0.1)',
  }
  const base = getBaseDynamicPricingSummary(tiered, { tokenUnit: 'M' })
  assert.equal(base?.group, undefined)
  assert.equal(base?.isMinimum, false)
  assert.equal(base?.tier?.label, 'base')
  assert.deepEqual(
    base?.tiers.map((tier) => tier.label),
    ['A', 'base']
  )
  assert.deepEqual(
    base?.entries.map((entry) => entry.formatted),
    ['$2', '$4', '$0.1']
  )
  assert.equal(
    getDynamicPricingSummary(tiered, { tokenUnit: 'M' })?.entries[0].formatted,
    '$0 – $30'
  )
})

test('group conditions are matched before comparing tier prices for a combination', () => {
  const tiered = {
    ...combined,
    combination_prices: {
      combo: [
        { group: 'first', ratio: 0.5 },
        { group: 'second', ratio: 2, subscription_model_ratio: 1.5 },
      ],
    },
    billing_mode: 'tiered_expr',
    billing_expr: 'group == "first" ? tier("A", p * 10) : tier("B", p * 1)',
  }
  const summary = getDynamicPricingSummary(tiered, {
    tokenUnit: 'M',
    selectedGroup: 'combo',
  })
  assert.equal(summary?.entries[0].formatted, '$3 – $5')
  assert.equal(
    getDynamicPricingSummary(tiered, { tokenUnit: 'M' })?.group,
    'normal'
  )
  assert.equal(
    getDynamicPricingSummary(tiered, {
      tokenUnit: 'M',
      selectedGroup: 'normal',
    })?.tier?.label,
    'B'
  )
})

test('an independent output price works with zero input price', () => {
  assert.equal(
    formatPrice(
      { ...model, token_prices: { input: 0, output: 1 } },
      'output',
      'M'
    ),
    '$0.1'
  )
})

test('one-hour cache write is independent of default writes and can be free', () => {
  const prices = { input: 3, output: 15, cache_write: 3.75, cache_write_1h: 0 }
  assert.equal(
    formatPrice({ ...model, token_prices: prices }, 'create_cache_1h', 'M'),
    '$0'
  )
})
