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
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import type { UsageAccount } from './types'
import { UsageDetails } from './usage-details'
import { UsageProgress } from './usage-progress'

const i18n = createInstance()
void i18n.init({ lng: 'zh', resources: { zh }, initAsync: false })
const windowData = {
  utilization: 20,
  resets_at: '',
  remaining_seconds: 0,
  window_stats: null,
}
const account: UsageAccount = {
  id: 1,
  account_id: 104,
  groups: [],
  available: false,
  last_error: 'upstream HTTP 503',
  fetched_at: 1797064120,
  usage: {
    updated_at: '',
    five_hour: windowData,
    seven_day: { ...windowData, window_id: 'window-104' },
  },
}

function render(
  overrides: Partial<UsageAccount> = {},
  variant: 'embedded' | 'card' = 'embedded'
) {
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <UsageDetails account={{ ...account, ...overrides }} variant={variant} />
    </I18nextProvider>
  )
}

test('account inventory and battery keep the nickname alongside the appropriate email and ID', () => {
  const data = { name: 'Aurora', email: 'private@example.org' }
  assert.match(render(data), /Aurora.*private@example.org/)
  const battery = render(data, 'card')
  assert.match(battery, /Aurora.*#104.*pr\*\*\*@example.org/)
  assert.doesNotMatch(battery, /private@example.org/)
  assert.match(render({ name: 'Aurora' }, 'card'), /Aurora.*#104/)
})

test('group usage shows the nickname and tier without admin account details', () => {
  const html = render(
    {
      name: 'Aurora',
      subscription_tier: 'prolite',
      available: true,
      last_error: '',
    },
    'card'
  )
  assert.match(html, /Aurora.*#104.*Pro 100/)
})

test('group health shows the adjusted cost and estimate in both windows, including a free base tier', () => {
  const stats = { cost: 18, standard_cost: 18, tokens: 50000, requests: 7 }
  const html = render(
    {
      id: -1,
      available: true,
      last_error: '',
      usage: {
        updated_at: '',
        five_hour: {
          ...windowData,
          window_stats: { ...stats, cost_without_long_context: 0 },
        },
        seven_day: {
          ...windowData,
          window_stats: { ...stats, cost_without_long_context: 12 },
        },
      },
    },
    'card'
  )
  assert.match(html, /5h 限额.*0\.00.*50\.0K.*0\.00.*250\.0K/)
  assert.match(html, /7d 限额.*12\.00.*50\.0K.*60\.00.*250\.0K/)
  assert.match(html, /已用金额.*按普通档价格展示.*预测金额.*按普通档价格展示/)
  assert.doesNotMatch(html, /18\.00|90\.00/)
})

test('group details keep current balances and mark the projected balances without logs', () => {
  const now = Date.now()
  const usage = {
    updated_at: new Date(now).toISOString(),
    five_hour: {
      ...windowData,
      remaining_seconds: 3 * 3600,
      resets_at: new Date(now + 3 * 3_600_000).toISOString(),
    },
    seven_day: {
      ...windowData,
      utilization: 50,
      remaining_seconds: 5 * 86400,
      resets_at: new Date(now + 5 * 86_400_000).toISOString(),
    },
  }
  const html = render(
    { id: -1, available: true, last_error: '', usage },
    'card'
  )
  assert.match(
    html,
    /5h 限额.*aria-valuenow="80".*已用 50%，剩余 50%.*left:50%/
  )
  assert.match(html, /7d 限额.*aria-valuenow="50".*2d 0h 后用尽额度.*left:0%/)
  assert.doesNotMatch(html, /本站消费日志|站外使用/)
  assert.doesNotMatch(render({ usage }), /竖线|tabindex="0"/i)

  const limited = render(
    { id: -1, available: true, last_error: '', usage, quota_percent: 90 },
    'card'
  )
  assert.equal(limited.match(/已冻结的 10%/g)?.length, 2)
  assert.match(limited, /用量上限为 90%[^"]*已用 50%，剩余 50%/)
  assert.match(limited, /用量上限为 90%[^"]*后用尽额度/)
  assert.doesNotMatch(
    render({ usage, quota_percent: 90 }),
    /已冻结|tabindex="0"/i
  )
})

test('OAuth usage dialog marks the high end of the used scale and keeps the forecast', () => {
  const html = renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <UsageProgress
        label='5h'
        measure='used'
        value={40}
        quotaPercent={85}
        now={0}
        projection={{ remaining: 20, at: 3600000 }}
      />
    </I18nextProvider>
  )
  assert.match(html, /aria-valuenow="40".*用量上限为 85%.*已冻结的 15%/)
  assert.match(
    html,
    /已用 80%，剩余 20%.*right-0[^"]*" style="width:15%".*left:80%/
  )
})

test('one error covers both historical windows, not the account or window ID', () => {
  const html = render()
  assert.equal(html.match(/role="alert"/g)?.length, 1)
  assert.match(
    html,
    /账号 #104.*aria-hidden="true" class="[^"]*blur-.*5h 限额.*7d 限额.*role="alert"/
  )
  assert.match(
    html,
    /<strong[^>]*>.*不可用 · upstream HTTP 503.*<\/strong>.*上次成功获取的数据（当前不可用）.*window-104/
  )
})

test('first fetch failure does not claim to have historical data', () => {
  const html = render({
    usage: null,
    fetched_at: 0,
    last_error: 'upstream HTTP 502',
  })
  assert.match(html, /不可用 · upstream HTTP 502/)
  assert.doesNotMatch(html, /上次成功获取的数据|role="progressbar"/)
})

test('a successful refresh shows both limits without the error mask', () => {
  const html = render({ available: true, last_error: '' })
  assert.match(html, /5h 限额.*7d 限额/)
  assert.doesNotMatch(html, /role="alert"|blur-|周限额/)
})
