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
  grantDateTime,
  grantPeriod,
  grantTimestamp,
  monthlyGrantPeriod,
} from './lib'

test('a Shanghai grant includes the selected final second, including one-second windows', () => {
  const when = '2026-12-26T00:00:47'
  const at = Date.UTC(2026, 11, 25, 16, 0, 47) / 1000
  assert.deepEqual(grantPeriod(when, when), {
    start_time: at,
    end_time: at + 1,
  })
  assert.equal(grantDateTime(at), when)
  assert.equal(grantTimestamp('2026-12-26T00:00'), at - 47)
  assert.equal(grantTimestamp('2026-12-26T00:00:00'), at - 47)
})

test('monthly defaults cover all of leap February and handle a year rollover', () => {
  const feb = monthlyGrantPeriod('2024-02')
  assert.deepEqual(feb, {
    start: '2024-02-01T00:00:00',
    end: '2024-02-29T23:59:59',
  })
  const range = grantPeriod(feb.start, feb.end)
  assert.equal(range.end_time - range.start_time, 29 * 86400)
  const dec = monthlyGrantPeriod('2026-12')
  assert.equal(
    grantDateTime(grantPeriod(dec.start, dec.end).end_time),
    '2027-01-01T00:00:00'
  )
})

test('invalid calendar days, partial times and fractions are rejected', () => {
  for (const value of [
    '',
    '2026-02-29T00:00:00',
    '2026-07-31T24:00',
    '2026-07-31T12:34:60',
    '2026-07-31T12:34:56.5',
  ]) {
    assert.ok(Number.isNaN(grantTimestamp(value)), value)
  }
})
