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
  concurrencyFields,
  concurrencyFieldsSchema,
  mergeConcurrencyPolicy,
} from './concurrency-policy'

test('missing queue limits default to four, but zero disables queuing', () => {
  assert.deepEqual(concurrencyFields('{}'), {
    group_default: 0,
    user_default: 4,
    channel_default: 8,
    queue_limit: 4,
  })
  assert.equal(concurrencyFields('{"queue_limit":0}').queue_limit, 0)
})

test('editing limits preserves hidden overrides and unknown options', () => {
  const saved = {
    group_default: 3,
    user_default: 0,
    channel_default: 20,
    groups: { vip: 0, default: 7 },
    users: { '42': 2 },
    channels: { '12': 0 },
    extra: { enabled: false },
  }
  const value = JSON.stringify(saved)
  const fields = concurrencyFields(value)
  assert.deepEqual(fields, {
    group_default: 3,
    user_default: 0,
    channel_default: 20,
    queue_limit: 4,
  })
  const updated = mergeConcurrencyPolicy(value, { ...fields, queue_limit: 0 })
  assert.deepEqual(JSON.parse(updated), { ...saved, queue_limit: 0 })
  const edited = mergeConcurrencyPolicy(updated, {
    ...concurrencyFields(updated),
    channel_default: 5,
  })
  assert.deepEqual(JSON.parse(edited), {
    ...saved,
    channel_default: 5,
    queue_limit: 0,
  })
})

test('queue limits must be integers from 0 to 100000000 inclusive', () => {
  const fields = concurrencyFields('{}')
  const accepts = (value: unknown): boolean =>
    concurrencyFieldsSchema.safeParse({ ...fields, queue_limit: value }).success

  for (const value of [0, 1, 4, 100000000]) assert.equal(accepts(value), true)
  for (const value of ['', null, -1, 1.5, 100000001]) {
    assert.equal(accepts(value), false)
  }
})
