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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import zh from '@/i18n/locales/zh.json'
import { createInstance } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import {
  canAccessDashboardSection,
  getDashboardSectionNavItems,
} from '../section-registry'
import { UsageStatsTable } from './usage-stats-table'

test('channel analytics is only listed and accessible for admins', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  const path = '/dashboard/channels'
  const admin = getDashboardSectionNavItems(i18n.t, { isAdmin: true })
  assert.equal(admin.find((item) => item.url === path)?.title, '渠道统计')
  assert.ok(
    !getDashboardSectionNavItems(i18n.t).some((item) => item.url === path)
  )
  assert.equal(canAccessDashboardSection('channels', true), true)
  assert.equal(canAccessDashboardSection('channels', false), false)
  assert.equal(canAccessDashboardSection('groups', false), true)
})

test('channel totals keep distinct IDs for duplicate names and deleted channels', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  const client = new QueryClient()
  const timeRange = { start_timestamp: 0, end_timestamp: 123 }
  const params = { ...timeRange, dimension: 'model' }
  const row = {
    channel_name: 'shared',
    model_name: 'model-a',
    token_used: 15,
    count: 2,
  }
  client.setQueryData(
    ['dashboard', 'quota-breakdown', 'channels', params],
    [
      { ...row, channel_id: 11 },
      { ...row, channel_id: 11, model_name: 'model-b' },
      { ...row, channel_id: 22 },
      { ...row, channel_id: 33, channel_name: undefined },
    ]
  )
  const html = renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <UsageStatsTable
          scope='channels'
          isAdmin
          filters={{
            period: 'all',
            timeRange,
            customRange: { start: new Date(0), end: new Date(123000) },
          }}
          onChange={() => {}}
        />
      </QueryClientProvider>
    </I18nextProvider>
  )
  client.clear()
  for (const text of [
    '渠道 / 模型',
    '#11',
    '#22',
    '#33',
    'model-b',
    '>60<',
    '>8<',
    '>3<',
  ]) {
    assert.ok(html.includes(text), text)
  }
  assert.equal(html.match(/>shared</g)?.length, 2)
  assert.equal(html.match(/>#11</g)?.length, 1)
  assert.ok(!html.includes('分组 / 模型'))
})
