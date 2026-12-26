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
import { test } from 'node:test'
import {
  modelPriceUpdate,
  pricingChange,
  readModelPrices,
  saveModelChanges,
} from './model-pricing-change'

test('model pricing retry does not submit successful metadata a second time', async () => {
  const calls: string[] = []
  const saveMetadata = async () => {
    calls.push('metadata')
  }
  const partial = await saveModelChanges({
    pricingOnly: false,
    saveMetadata,
    savePrices: async () => {
      calls.push('pricing')
      throw new Error('pricing unavailable')
    },
  })
  assert.equal(partial.pricingPending, true)
  const completed = await saveModelChanges({
    pricingOnly: partial.pricingPending,
    saveMetadata,
    savePrices: async () => {
      calls.push('pricing')
    },
  })
  assert.equal(completed.pricingPending, false)
  assert.deepEqual(calls, ['metadata', 'pricing', 'pricing'])
})

test('a rejected model create never attempts to write prices', async () => {
  let writes = 0
  await assert.rejects(
    saveModelChanges({
      pricingOnly: false,
      saveMetadata: async () => {
        throw new Error('conflict')
      },
      savePrices: async () => {
        writes++
      },
    }),
    /conflict/
  )
  assert.equal(writes, 0)
})

test('a rename and free fixed price use one atomic update and preserve unrelated prices', () => {
  const prices = {
    token: { old: { input: 1, output: 2 }, other: { input: 3, output: 4 } },
    fixed: { latest: 6 },
  }
  const change = pricingChange(
    { model_name: 'new', pricingMode: 'per-request', price: '0', pricing: {} },
    'old'
  )
  const request = modelPriceUpdate(prices, change)
  assert.ok(request)
  assert.equal(request.key, 'ModelPricing')
  const result = JSON.parse(request.value)
  assert.deepEqual(JSON.parse(result.ModelTokenPrices), {
    other: { input: 3, output: 4 },
  })
  assert.deepEqual(JSON.parse(result.ModelPrice), { new: 0, latest: 6 })
  assert.ok(prices.token.old)
  const saved = readModelPrices({
    success: true,
    message: '',
    data: Object.entries(result).map(([key, value]) => ({
      key,
      value: String(value),
    })),
  })
  assert.equal(modelPriceUpdate(saved, change), null)
})

test('pricing edits require intact catalogs and independently supplied token prices', () => {
  assert.throws(() =>
    readModelPrices({
      success: true,
      message: '',
      data: [{ key: 'ModelPrice', value: '{}' }],
    })
  )
  assert.throws(() =>
    pricingChange({
      model_name: 'test',
      pricingMode: 'per-token',
      pricing: { input: '0' },
    })
  )
  const change = pricingChange({
    model_name: 'test',
    pricingMode: 'per-token',
    pricing: { input: '0', output: '1.25' },
  })
  assert.deepEqual(change.token, { input: 0, output: 1.25 })
})

test('creating metadata without explicit pricing preserves a pre-existing catalog entry', () => {
  const change = pricingChange({
    model_name: 'served',
    pricingMode: 'per-token',
    pricing: {},
  })
  assert.equal(
    modelPriceUpdate({ token: {}, fixed: { served: 0.2 } }, change),
    null
  )
})
