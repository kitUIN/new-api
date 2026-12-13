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
import dayjs from '@/lib/dayjs'
import { formatTimestamp } from '@/lib/format'
import {
  canAccessDashboardSection,
  getDashboardSectionNavItems,
} from '@/features/dashboard/section-registry'
import type { UpstreamWindowStat } from '@/features/dashboard/types'
import WindowStats from './window-stats'

test('window stats default to the last 30 days, compare whole cycles and distinguish unknown usage from zero', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  const client = new QueryClient()
  const today = dayjs()
  const params = {
    start_timestamp: today.subtract(29, 'day').startOf('day').unix(),
    end_timestamp: today.endOf('day').unix(),
    p: 1,
    page_size: 10,
  }
  const row: UpstreamWindowStat = {
    window_key: 'key',
    base_url: 'https://upstream.example',
    provider_name: 'Provider',
    account_id: 77,
    account_name: 'Aurora',
    local_account_id: 3,
    window_id: '7d_opaque',
    status: 'historical',
    requests: 12,
    prompt_tokens: 40,
    completion_tokens: 3,
    quota: 250000,
    first_call: 10,
    last_call: 20,
    first_seen_at: 15,
    fetched_at: 30,
    snapshot: {
      utilization: null,
      remaining_seconds: 0,
      resets_at: '',
      window_stats: { requests: 0, tokens: 123, cost: 1.5, standard_cost: 1.5 },
    },
  }
  client.setQueryData(
    ['dashboard', 'admin', 'seven-day-windows', undefined, params],
    {
      page: 1,
      page_size: 10,
      total: 13,
      items: [
        row,
        {
          ...row,
          window_key: 'next',
          window_id: '7d_next',
          started_at: 100,
          resets_at: 700,
        },
      ],
    }
  )
  const html = renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <WindowStats />
      </QueryClientProvider>
    </I18nextProvider>
  )
  client.clear()
  for (const text of [
    '7d_opaque',
    '历史周期',
    '7d 额度周期对账',
    '首次观测',
    '末次观测',
    `>${formatTimestamp(10)}<`,
    `>${formatTimestamp(30)}<`,
    '周期开始',
    '重置时间',
    `>${formatTimestamp(100)}<`,
    `>${formatTimestamp(700)}<`,
    '下一页',
    'Aurora',
    '上游 ID #77',
    '本地 ID #3',
    'https://upstream.example',
    '>12<',
    '>0<',
    '>43<',
    '>123<',
  ]) {
    assert.ok(html.includes(text), text)
  }
  assert.ok(!html.includes('0%'))
})

test('reconciliation is an independent admin-only dashboard section', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  const path = '/dashboard/seven-day-windows'
  const admin = getDashboardSectionNavItems(i18n.t, { isAdmin: true })
  assert.equal(
    admin.find((item) => item.url === path)?.title,
    '7d 额度周期对账'
  )
  assert.ok(
    !getDashboardSectionNavItems(i18n.t).some((item) => item.url === path)
  )
  assert.equal(canAccessDashboardSection('seven-day-windows', false), false)
  assert.equal(canAccessDashboardSection('seven-day-windows', true), true)
  assert.equal(canAccessDashboardSection('unknown', true), false)
  assert.equal(canAccessDashboardSection('models', false), true)
})
