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
import { parseRows, serializeRows } from './key-value-rows'

test('visual editing preserves nested endpoints, explicit zeroes and string values on untouched rows', () => {
  const data = {
    endpoint: { path: '/v1', method: 'POST' },
    string: '0',
    disabled: false,
    count: 0,
  }
  const rows = parseRows(JSON.stringify(data))
  assert.ok(rows)
  const { text } = serializeRows(
    [...rows, { id: 4, key: 'extra', value: '1.5' }],
    'any'
  )
  assert.deepEqual(JSON.parse(text), { ...data, extra: 1.5 })
})

test('model mapping keeps numeric names as strings and detects duplicate sources after trimming', () => {
  const rows = parseRows('{"001":"0"}')
  assert.ok(rows)
  assert.equal(JSON.parse(serializeRows(rows, 'string').text)['001'], '0')
  assert.deepEqual(
    serializeRows([...rows, { id: 1, key: ' 001 ', value: 'x' }], 'string')
      .duplicates,
    ['001']
  )
  assert.equal(parseRows('['), null)
  assert.equal(parseRows('[]'), null)
  assert.deepEqual(parseRows(''), [])
})
