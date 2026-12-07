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
import { refundAmountSchema, refundAmountToCents } from './refund'

test('refund amounts preserve cents and allow fractions below one yuan', () => {
  assert.equal(refundAmountToCents('0.01'), 1)
  assert.equal(refundAmountToCents('0.50'), 50)
  assert.equal(refundAmountToCents('1.01'), 101)
  const schema = refundAmountSchema(50, 'invalid')
  for (const amount of ['0.01', '0.5', '0.50'])
    assert.equal(schema.safeParse({ amount }).success, true)
  for (const amount of [
    '0',
    '-1',
    '0.51',
    'NaN',
    'Infinity',
    '1e2',
    '0.001',
    '',
  ])
    assert.equal(schema.safeParse({ amount }).success, false)
})
