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
import { useSystemConfigStore } from '@/stores/system-config-store'
import { formatLogCostAmounts, formatLogQuota } from './format'

test('traffic fee matches settlement precision without changing other log amounts', () => {
  assert.deepEqual(formatLogCostAmounts(61728, 2500), {
    settled: '$0.123456',
    traffic: '$0.005000',
  })
  assert.deepEqual(formatLogCostAmounts(61700, 2500), {
    settled: '$0.1234',
    traffic: '$0.0050',
  })
  assert.equal(formatLogQuota(2500), '$0.005')
  assert.deepEqual(formatLogCostAmounts(500000), { settled: '$1' })
  assert.deepEqual(formatLogCostAmounts(500000, 0), { settled: '$1' })
})

test('a small traffic fee stays visible even when settlement is a whole unit', () => {
  assert.deepEqual(formatLogCostAmounts(500000, 1), {
    settled: '$1.000000',
    traffic: '$0.000002',
  })
})

test('alignment uses the displayed currency and leaves token counts as integers', (t) => {
  const { config } = useSystemConfigStore.getState()
  t.after(() => useSystemConfigStore.setState({ config }))
  const currency = {
    ...config.currency,
    quotaDisplayType: 'CUSTOM' as const,
    customCurrencySymbol: 'cr.',
    customCurrencyExchangeRate: 2,
  }
  useSystemConfigStore.setState({ config: { ...config, currency } })
  assert.deepEqual(formatLogCostAmounts(61728, 2500), {
    settled: 'cr.0.246912',
    traffic: 'cr.0.010000',
  })
  useSystemConfigStore.setState({
    config: {
      ...config,
      currency: { ...currency, quotaDisplayType: 'TOKENS' },
    },
  })
  assert.deepEqual(formatLogCostAmounts(61728, 2500), {
    settled: '61728',
    traffic: '2500',
  })
})
