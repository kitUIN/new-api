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
import { QueryClient, QueryObserver } from '@tanstack/react-query'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { editRecordOptions } from './use-edit-record'

test('switching editor records ignores out-of-order responses and keeps a stable draft snapshot', async (t) => {
  const client = new QueryClient()
  let release: () => void = () => {}
  const barrier = new Promise<void>((resolve) => {
    release = resolve
  })
  let reads = 0
  const read = async (id: number) => {
    reads++
    if (id === 1) await barrier
    return { success: true, data: { id, name: 'row-' + id } }
  }
  const first = editRecordOptions('first', 1, read)
  const second = editRecordOptions('second', 2, read)
  const pending = client.fetchQuery(first)
  const observer = new QueryObserver(client, second)
  const unsubscribe = observer.subscribe(() => {})
  t.after(() => {
    unsubscribe()
    client.clear()
  })
  await observer.refetch()
  release()
  await pending
  assert.deepEqual(observer.getCurrentResult().data, { id: 2, name: 'row-2' })
  await client.invalidateQueries({ queryKey: ['edit-record'] })
  assert.equal(observer.shouldFetchOnWindowFocus(), false)
  assert.equal(reads, 2)
  const reopened = editRecordOptions('reopened', 2, read)
  await client.fetchQuery(reopened)
  assert.equal(reads, 3)
})

test('an editor rejects a wrong record and a failed response even with cached-looking data', async () => {
  const client = new QueryClient()
  try {
    for (const result of [
      { success: true, data: { id: 2 } },
      { success: false, data: { id: 1 } },
      { success: true, data: undefined },
    ]) {
      const options = editRecordOptions('key', 1, async () => result)
      await assert.rejects(client.fetchQuery(options), /Failed to load/)
      assert.equal(client.getQueryData(options.queryKey), undefined)
    }
  } finally {
    client.clear()
  }
})
