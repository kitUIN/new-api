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
import { getConcurrencyBadge } from './group-concurrency'

test('group concurrency uses inclusive 80% and 100% thresholds', () => {
  assert.equal(getConcurrencyBadge(0, 8)?.dot, 'bg-gray-400')
  assert.equal(getConcurrencyBadge(6, 8)?.dot, 'bg-green-500')
  assert.equal(getConcurrencyBadge(4, 5)?.dot, 'bg-yellow-400')
  assert.equal(getConcurrencyBadge(7, 8)?.dot, 'bg-yellow-400')
  assert.deepEqual(getConcurrencyBadge(8, 8), {
    text: '8/8',
    dot: 'bg-red-500',
  })
  assert.equal(getConcurrencyBadge(9, 8)?.dot, 'bg-red-500')
})

test('unlimited and unavailable concurrency are distinct from saturation and idle', () => {
  assert.equal(getConcurrencyBadge(0, 0)?.dot, 'bg-gray-400')
  assert.deepEqual(getConcurrencyBadge(8, 0), {
    text: '8/∞',
    dot: 'bg-green-500',
  })
  assert.equal(getConcurrencyBadge(null, 8), null)
})
