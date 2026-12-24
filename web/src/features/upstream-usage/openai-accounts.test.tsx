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
import { OpenAIAccounts } from './openai-accounts'
import type { LocalAccount } from './openai-api'

const i18n = createInstance()
void i18n.init({ lng: 'zh', resources: { zh }, initAsync: false })

const account: LocalAccount = {
  id: 7,
  account_id: '6435eac9-21b3-44b4-a566-0c2a288ae759',
  name: 'Aurora',
  user_id: 'user-7',
  email: 'aurora@example.org',
  plan_type: 'plus',
  subscription_expires_at: '',
  expires_at: 4102444800,
  has_proxy: false,
  proxy_id: 0,
  refresh_failed: false,
  disable_training: false,
  privacy_mode: '',
  retry_after: 0,
  limited_until: 0,
  concurrency_limit: null,
  reauth_required: false,
  groups: [],
  channels: null,
  updated_at: 1704067200,
  reset: {
    version: 0,
    five_hour: 0,
    seven_day: 0,
    scheduled_at: 0,
    result: '',
    windows: 0,
    last_at: 0,
    busy_until: 0,
    auto_hold: false,
    source: '',
  },
}

const fiveHour = {
  utilization: 0,
  resets_at: '2099-01-01T05:00:00Z',
  remaining_seconds: 18000,
  window_stats: null,
}
const usage = {
  updated_at: '2026-12-24T07:28:00Z',
  five_hour: fiveHour,
  seven_day: {
    ...fiveHour,
    window_id: 'codex-week',
    utilization: 78,
    resets_at: '2099-01-08T00:00:00Z',
  },
}

function render(snapshot?: LocalAccount['usage']) {
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <OpenAIAccounts
          accounts={[{ ...account, usage: snapshot }]}
          models={[]}
          onAuthorize={() => {}}
        />
      </QueryClientProvider>
    </I18nextProvider>
  )
}

test('local OAuth cards show both limits and the weekly battery without remote IDs or stats', () => {
  const html = render(usage)
  assert.match(html, /本地 ID.*#7.*7d 剩余.*22%.*Aurora/)
  assert.ok(html.includes(account.account_id))
  assert.doesNotMatch(html, /上游 ID/)
  assert.match(html, /5h 限额.*aria-valuenow="100".*请求数: —/)
  assert.match(html, /7d 限额.*aria-valuenow="22".*codex-week/)
  assert.match(html, /2026-12-24T07:28:00.000Z/)
  assert.doesNotMatch(html, /2024-01-01T00:00:00.000Z/)
})

test('the 5h ring and reported stats share the window used for the progress bar', () => {
  const html = render({
    ...usage,
    five_hour: {
      ...fiveHour,
      utilization: 25,
      window_stats: {
        cost: 109.27,
        tokens: 148800000,
        requests: 1002,
        standard_cost: 0,
      },
    },
  })
  assert.match(html, /5h 剩余：75.0%/)
  assert.match(html, /aria-valuenow="75".*109.27.*148.8M.*1,002/)
})

test('missing, reset and unknown windows never imply full capacity', () => {
  assert.doesNotMatch(render(), /role="progressbar"|7d 剩余/)
  const short = render({ ...usage, seven_day: null })
  assert.match(short, /5h 限额.*aria-valuenow="100"/)
  assert.doesNotMatch(short, /7d 剩余|7d 限额/)
  const stale = render({
    ...usage,
    five_hour: { ...fiveHour, resets_at: '2020-01-01T00:00:00Z' },
    seven_day: { ...usage.seven_day, utilization_unknown: true },
  })
  assert.match(stale, /5h 限额 · 未知.*7d 限额 · 未知/)
  assert.doesNotMatch(stale, /role="progressbar"|7d 剩余/)
})
