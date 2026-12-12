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
import { groupChannelDraft, groupChannelRows } from './group-channel-draft'

const option = {
  id: 8,
  name: 'primary',
  models: ['a'],
  status: 1,
  priority: 2,
  weight: 3,
  concurrency_limit: 4,
}

test('channel defaults are never copied into a new binding', () => {
  const row = groupChannelDraft(option)
  assert.deepEqual(row.overrides, {
    priority: '',
    weight: '',
    concurrency_limit: '',
  })
  const [saved] = groupChannelRows.parse([row])
  assert.equal(JSON.stringify(saved.overrides), '{}')
})

test('explicit zero survives edits, clearing one field restores only that default', () => {
  const row = groupChannelDraft({
    ...option,
    status: 2,
    overrides: { priority: 0, weight: 0, concurrency_limit: 0 },
  })
  assert.deepEqual(groupChannelRows.parse([row])[0].overrides, {
    priority: 0,
    weight: 0,
    concurrency_limit: 0,
  })
  row.overrides.weight = ' '
  row.overrides.priority = '-9'
  assert.deepEqual(groupChannelRows.parse([row])[0].overrides, {
    priority: -9,
    weight: undefined,
    concurrency_limit: 0,
  })
})

test('invalid, fractional, and out-of-range values block saving', () => {
  for (const patch of [
    { priority: '1.2' },
    { priority: '-' },
    { weight: '-1' },
    { concurrency_limit: '100000001' },
    { concurrency_limit: '1e5' },
  ]) {
    const row = groupChannelDraft(option)
    Object.assign(row.overrides, patch)
    assert.equal(groupChannelRows.safeParse([row]).success, false)
  }
})
