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
import { expiryDuration, upcomingExpirations } from './temporary-quota'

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

test('include the seven-day boundary and keep distinct lots in expiry order', () => {
  const now = 1700000000
  const week = { quota: 2, expires_at: now + 604800, description: 'signup' }
  const first = { quota: 6, expires_at: now + 1, description: 'bonus' }
  const second = { ...first, quota: 12, description: 'other' }
  const lots = [week, first, second]
  assert.deepEqual(upcomingExpirations(lots, now), {
    lots: [first, second, week],
    total: 20,
  })
  assert.equal(lots[0], week)
})

test('hide the badge for expired, unlimited, empty or later credits', () => {
  const now = 1700000000
  const lot = { quota: 1, expires_at: now, description: 'bonus' }
  const lots = [
    lot,
    { ...lot, expires_at: now - 1 },
    { ...lot, expires_at: 0 },
    { ...lot, expires_at: now + 604801 },
    { ...lot, expires_at: now + 1, quota: 0 },
  ]
  assert.deepEqual(upcomingExpirations(lots, now), { lots: [], total: 0 })
})
