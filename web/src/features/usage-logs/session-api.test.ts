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
import { api } from '@/lib/api'
import { getRelaySessions } from './session-api'

test('batch selection keeps the applied search and time window and is admin-only', async () => {
  const adapter = api.defaults.adapter
  const requests: { url?: string; params: unknown }[] = []
  api.defaults.adapter = async (config) => {
    requests.push({ url: config.url, params: config.params })
    return {
      config,
      status: 200,
      statusText: 'OK',
      headers: {},
      data: { success: true, data: { items: [], total: 0 } },
    }
  }
  try {
    const filter = {
      page: 1,
      search: '#134',
      includeLocked: true,
      lockedOnly: true,
    }
    await getRelaySessions({ ...filter, isAdmin: true })
    await getRelaySessions({ ...filter, isAdmin: false })
    assert.deepEqual(requests, [
      {
        url: '/api/log/sessions',
        params: {
          p: 1,
          page_size: 100,
          search: '#134',
          include_locked: true,
          locked_only: true,
        },
      },
      {
        url: '/api/log/self/sessions',
        params: {
          p: 1,
          page_size: 20,
          search: '#134',
          include_locked: false,
          locked_only: false,
        },
      },
    ])
  } finally {
    api.defaults.adapter = adapter
  }
})
