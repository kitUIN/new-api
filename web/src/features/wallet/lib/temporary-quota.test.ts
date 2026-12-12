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
import { expiryDuration, groupExpirations } from './temporary-quota'

test('expiry display changes precision strictly below three days and one day', () => {
  assert.deepEqual(expiryDuration(259200), {
    key: 'temporary.expiryDays',
    days: 3,
  })
  assert.deepEqual(expiryDuration(259199), {
    key: 'temporary.expiryHours',
    hours: 71,
  })
  assert.deepEqual(expiryDuration(86400), {
    key: 'temporary.expiryHours',
    hours: 24,
  })
  assert.deepEqual(expiryDuration(86399), {
    key: 'temporary.expiryMinutes',
    hours: 23,
    minutes: 59,
  })
  assert.deepEqual(expiryDuration(45), {
    key: 'temporary.expiryMinutes',
    hours: 0,
    minutes: 1,
  })
})
test('merge identical expirations and omit expired and unlimited credits', () => {
  assert.deepEqual(
    groupExpirations(
      [
        { quota: 2, expires_at: 20 },
        { quota: 3, expires_at: 10 },
        { quota: 4, expires_at: 0 },
        { quota: 5, expires_at: 20 },
        { quota: 1, expires_at: 15 },
      ],
      10
    ),
    [
      [15, 1],
      [20, 7],
    ]
  )
})
