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
import zh from '@/i18n/locales/zh.json'
import { createInstance } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { LOG_TYPE_ENUM } from '../../constants'
import { buildDetailSegments } from './common-logs-columns'

test('only standalone searches show Web Search in the Chinese details column', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  const log = { type: LOG_TYPE_ENUM.CONSUME, quota: 0.001 }
  const search = {
    request_path: '/v1/alpha/search',
    web_search: true,
    web_search_call_count: 1,
    group_ratio: 0.1,
  }

  assert.deepEqual(buildDetailSegments(log, search, i18n.t), [
    { text: 'Web Search' },
  ])
  const response = { ...search, request_path: '/v1/responses' }
  assert.deepEqual(buildDetailSegments(log, response, i18n.t), [
    { text: `${i18n.t('Group Ratio')} 0.1x` },
  ])
})
