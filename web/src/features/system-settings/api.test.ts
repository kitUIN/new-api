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
import { updateSystemOption } from './api'

test('a settings validation error rejects even with HTTP 200', async (t) => {
  const original = api.defaults.adapter
  t.after(() => {
    api.defaults.adapter = original
  })
  api.defaults.adapter = async (config) => ({
    status: 200,
    statusText: 'OK',
    headers: {},
    config,
    data: { success: false, message: 'Invalid FAQ' },
  })
  await assert.rejects(
    updateSystemOption({ key: 'console_setting.faq', value: '[]' }),
    /Invalid FAQ/
  )
})
