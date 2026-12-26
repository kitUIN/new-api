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
import { isCancel, AxiosError } from 'axios'
import { QueryClient } from '@tanstack/react-query'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { useAuthStore } from '@/stores/auth-store'
import { api } from './api'
import { userGroupsQueryOptions, userGroupsKey } from './group-queries'
import { observeSession } from './session'

const first = { id: 11, role: 1, username: 'user-a' }
const second = { id: 22, role: 1, username: 'user-b' }

test('logout clears verification, private results and in-flight requests, but keeps public status', async (t) => {
  const client = new QueryClient()
  const original = useAuthStore.getState()
  const adapter = api.defaults.adapter
  const store = new Map<string, string>()
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'window')
  Object.defineProperty(globalThis, 'window', {
    value: {
      localStorage: {
        getItem: (key: string) => store.get(key) ?? null,
        setItem: (key: string, value: string) => store.set(key, value),
        removeItem: (key: string) => store.delete(key),
      },
    },
    configurable: true,
  })
  let redirects = 0
  const unsubscribe = observeSession(client, () => redirects++)
  t.after(() => {
    unsubscribe()
    client.clear()
    api.defaults.adapter = adapter
    useAuthStore.setState(original)
    if (previous) Object.defineProperty(globalThis, 'window', previous)
    else Reflect.deleteProperty(globalThis, 'window')
  })
  const { setUser, reset } = original.auth
  setUser(first, true)
  client.setQueryData(['status'], { version: '1' })
  client.setQueryData(['keys'], ['A'])
  let complete!: () => void
  api.defaults.adapter = async (config) => {
    const uid = String(config.headers['New-Api-User'])
    if (uid === '11')
      await new Promise<void>((resolve) => {
        complete = resolve
      })
    return { data: { uid }, config, headers: {}, status: 200, statusText: 'OK' }
  }
  const old = api.get('/fixture')
  assert.equal(old, api.get('/fixture'))
  reset()
  assert.equal(redirects, 1)
  assert.equal(store.has('uid'), false)
  assert.equal(store.has('user'), false)
  assert.equal(useAuthStore.getState().auth.verified, false)
  assert.equal(client.getQueryData(['keys']), undefined)
  assert.deepEqual(client.getQueryData(['status']), { version: '1' })
  setUser(second, true)
  assert.equal((await api.get('/fixture')).data.uid, '22')
  complete()
  await assert.rejects(old, isCancel)
  assert.equal(useAuthStore.getState().auth.user?.id, 22)
  client.setQueryData(['keys'], ['B'])
  api.defaults.adapter = async (config) => {
    throw new AxiosError('expired', undefined, config, null, {
      status: 401,
      statusText: 'Unauthorized',
      headers: {},
      config,
      data: null,
    })
  }
  await assert.rejects(api.get('/expired'))
  assert.equal(redirects, 2)
  assert.equal(useAuthStore.getState().auth.user, null)
  assert.equal(client.getQueryData(['keys']), undefined)
})

test('all group views share a prefix, scoped to the current account and role', async (t) => {
  const client = new QueryClient()
  const original = useAuthStore.getState()
  t.after(() => {
    client.clear()
    useAuthStore.setState(original)
  })
  original.auth.setUser(first)
  const groups = userGroupsQueryOptions().queryKey
  const withModels = userGroupsQueryOptions(true).queryKey
  assert.notDeepEqual(groups, withModels)
  for (const key of [groups, withModels])
    client.setQueryData(key, { success: true })
  await client.invalidateQueries({ queryKey: userGroupsKey })
  for (const key of [groups, withModels])
    assert.equal(client.getQueryState(key)?.isInvalidated, true)
  original.auth.setUser(second)
  assert.notDeepEqual(userGroupsQueryOptions().queryKey, groups)
  original.auth.setUser({ ...first, role: 10 })
  assert.notDeepEqual(userGroupsQueryOptions().queryKey, groups)
})
