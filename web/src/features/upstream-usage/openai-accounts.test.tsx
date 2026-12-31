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
import {
  openAIWindowStatsKey,
  proxiesKey,
  proxyProbeKey,
  type LocalAccount,
  type UpstreamProxy,
} from './openai-api'
import { UpstreamProxies } from './upstream-proxies'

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

const disabledProxy: UpstreamProxy = {
  id: 2,
  name: 'Office',
  enabled: false,
  endpoint: 'http://localhost:8080',
  authenticated: true,
  accounts: 1,
}

function render(
  snapshot?: LocalAccount['usage'],
  proxy?: UpstreamProxy,
  totals?: LocalAccount['usage'],
  overrides?: Partial<LocalAccount>
) {
  const client = new QueryClient()
  if (proxy) client.setQueryData(proxiesKey, [proxy])
  if (totals)
    client.setQueryData(openAIWindowStatsKey, { [account.id]: totals })
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <OpenAIAccounts
          accounts={[
            {
              ...account,
              ...overrides,
              usage: snapshot,
              has_proxy: Boolean(proxy),
              proxy_id: proxy?.id ?? 0,
            },
          ]}
          models={[]}
          onAuthorize={() => {}}
        />
      </QueryClientProvider>
    </I18nextProvider>
  )
}

test('quota limits distinguish existing sessions from a full pause', () => {
  const limits = {
    quota_percent: 95,
    new_session_percent: 80,
    new_sessions_blocked_until: 4102444800,
  }
  const soft = render(usage, undefined, undefined, limits)
  assert.match(soft, /用量限制 · 95%/)
  assert.match(soft, /禁止新会话/)
  assert.doesNotMatch(soft, /账号限流/)
  const hard = render(usage, undefined, undefined, {
    ...limits,
    limited_until: 4102444800,
  })
  assert.match(hard, /账号限流/)
  assert.doesNotMatch(hard, /禁止新会话/)
})

test('OAuth cards mark the frozen share even when there is no usage forecast', () => {
  const html = render(usage, undefined, undefined, {
    quota_percent: 90,
    new_session_percent: 80,
  })
  assert.equal(html.match(/用量上限为 90%.*?已冻结的 10%/g)?.length, 2)
  assert.equal(
    html.match(/bg-sky-300[^"]*left-0[^"]*" style="width:10%"/g)?.length,
    2
  )
  assert.match(html, /5h 限额.*aria-valuenow="100".*tabindex="0"/i)
  assert.match(html, /7d 限额.*aria-valuenow="22".*tabindex="0"/i)
  const unrestricted = render(usage, undefined, undefined, {
    quota_percent: 100,
    new_session_percent: 80,
  })
  assert.doesNotMatch(unrestricted, /已冻结|bg-sky-300/)
})

test('a disabled proxy pauses its linked account and keeps the binding visible', () => {
  const html = render(usage, disabledProxy)
  assert.match(html, /已暂停/)
  assert.match(html, /代理 · Office.*已禁用/)
  assert.doesNotMatch(
    render(usage, { ...disabledProxy, enabled: true }),
    /已暂停|已禁用/
  )
})

test('disabled proxies still show both manual checks with separate results', () => {
  const client = new QueryClient()
  client.setQueryData(proxiesKey, [disabledProxy])
  const key = [...proxyProbeKey(disabledProxy.id), disabledProxy.endpoint]
  client.setQueryData([...key, 'latency'], { ok: true, latency_ms: 42 })
  client.setQueryData([...key, 'gpt'], {
    ok: false,
    status_code: 407,
    latency_ms: 7,
  })
  const html = renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <UpstreamProxies />
      </QueryClientProvider>
    </I18nextProvider>
  )
  assert.match(html, /role="switch"/)
  assert.match(html, /aria-checked="false"/)
  assert.match(html, /已禁用.*延迟检测.*42 ms.*GPT 连通性.*代理认证失败/)
  assert.doesNotMatch(html, /已连通/)
})

test('local OAuth cards show both limits and the weekly battery without remote IDs or stats', () => {
  const html = render(usage)
  assert.match(html, /本地 ID.*#7.*7d 剩余.*22%.*Aurora/)
  assert.ok(html.includes(account.account_id))
  assert.doesNotMatch(html, /上游 ID/)
  assert.match(html, /5h 限额.*aria-valuenow="100".*请求数: —/)
  assert.match(html, /7d 限额.*aria-valuenow="22".*codex-week/)
  assert.doesNotMatch(html, /本站消费日志|站外使用|电池显示|竖线/)
  assert.match(html, /2026-12-24T07:28:00.000Z/)
  assert.doesNotMatch(html, /2024-01-01T00:00:00.000Z/)
})

test('OAuth bars show the quota forecast without waiting for log totals', () => {
  const now = Date.now()
  const html = render({
    updated_at: new Date(now).toISOString(),
    five_hour: {
      ...fiveHour,
      utilization: 50,
      remaining_seconds: 4 * 3600,
      resets_at: new Date(now + 4 * 3_600_000).toISOString(),
    },
    seven_day: {
      ...usage.seven_day,
      utilization: 30,
      remaining_seconds: 4 * 86400,
      resets_at: new Date(now + 4 * 86_400_000).toISOString(),
    },
  })
  assert.match(html, /5h 限额.*1h 0m 后用尽额度.*left:0%/)
  assert.match(html, /7d 限额.*已用 70%，剩余 30%.*left:30%/)
})

test('OAuth estimates use the local costs and tokens for each window separately', () => {
  const snapshot = {
    ...usage,
    five_hour: { ...fiveHour, utilization: 25 },
    seven_day: { ...usage.seven_day, utilization: 50 },
  }
  const html = render(snapshot, undefined, {
    ...usage,
    five_hour: {
      ...fiveHour,
      window_stats: {
        cost: 109.27,
        tokens: 148800000,
        requests: 1002,
        standard_cost: 0,
      },
    },
    seven_day: {
      ...usage.seven_day,
      window_stats: {
        cost: 120,
        tokens: 160000000,
        requests: 1100,
        standard_cost: 120,
      },
    },
  })
  assert.match(html, /5h 剩余：75.0%/)
  assert.match(
    html,
    /aria-valuenow="75".*109\.27.*148\.8M.*1,002.*437\.08.*595\.2M/
  )
  assert.match(html, /7d 限额.*120\.00.*160\.0M.*1,100.*240\.00.*320\.0M/)
  assert.doesNotMatch(html, /本站消费日志|站外使用/)
})

test('OAuth shows standard context costs without changing tokens or utilization', () => {
  const html = render(
    {
      ...usage,
      five_hour: { ...fiveHour, utilization: 50 },
      seven_day: { ...usage.seven_day, utilization: 25 },
    },
    undefined,
    {
      ...usage,
      five_hour: {
        ...fiveHour,
        window_stats: {
          cost: 15,
          standard_cost: 15,
          cost_without_long_context: 10,
          tokens: 750000,
          requests: 2,
        },
      },
      seven_day: {
        ...usage.seven_day,
        window_stats: {
          cost: 709.1677507,
          standard_cost: 709.1677507,
          cost_without_long_context: 557.6025235,
          tokens: 843259662,
          requests: 5557,
        },
      },
    }
  )
  assert.match(html, /5h 限额.*10\.00.*750\.0K.*20\.00.*1\.5M/)
  assert.match(
    html,
    /7d 限额.*aria-valuenow="75".*557\.60.*843\.3M.*5,557.*2,230\.41.*3\.4B/
  )
  assert.doesNotMatch(html, /709\.17|2,836\.67/)
})

test('late OAuth totals only apply to the matching period after a reset', () => {
  const totals = {
    ...usage,
    five_hour: {
      ...fiveHour,
      window_id: 'short-old',
      window_stats: { cost: 8, tokens: 50, requests: 3, standard_cost: 8 },
    },
    seven_day: {
      ...usage.seven_day,
      window_stats: { cost: 12, tokens: 70, requests: 9, standard_cost: 12 },
    },
  }
  const snapshot = {
    ...usage,
    five_hour: { ...fiveHour, window_id: 'short-new' },
  }
  const html = render(snapshot, undefined, totals)
  assert.match(html, /5h 限额.*请求数: —.*7d 限额.*请求数: 9/)
  assert.doesNotMatch(html, /请求数: 3/)
  const next = render(
    { ...snapshot, seven_day: { ...usage.seven_day, window_id: 'next-week' } },
    undefined,
    totals
  )
  assert.doesNotMatch(next, /请求数: [39]/)
})

test('missing, reset and unknown windows never imply full capacity', () => {
  assert.match(render(), /点击「用量」查询 5h 和 7d 限额/)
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

test('reset cards and credits stay compact, channels have their own row, and footer actions have icons', () => {
  const client = new QueryClient()
  const html = renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <OpenAIAccounts
          accounts={[
            {
              ...account,
              usage,
              channels: [
                {
                  id: 185,
                  name: '大猫猫新',
                  status: 1,
                  concurrency_used: 2,
                  concurrency_limit: 5,
                },
              ],
              reset: {
                ...account.reset,
                snapshot: {
                  expires_at: [4102444800],
                  balance: '12',
                  fetched_at: 1704067200,
                },
              },
            },
          ]}
          models={[]}
          onAuthorize={() => {}}
        />
      </QueryClientProvider>
    </I18nextProvider>
  )
  assert.match(html, /本地 ID.*#7.*aria-label="访问令牌到期:/)
  assert.match(html, /重置卡.*1.*点数.*12/)
  assert.match(html, /Codex 点数余额 12/)
  assert.match(html, /并发.*2\/5/)
  assert.match(
    html,
    /#185 · 大猫猫新[\s\S]*创建渠道[\s\S]*未绑定分组[\s\S]*绑定分组/
  )
  const footer = html.match(/<footer[\s\S]*?<\/footer>/)?.[0] ?? ''
  assert.doesNotMatch(footer, /创建渠道|bg-primary/)
  assert.match(
    footer,
    /<svg[^>]*>[\s\S]*用量[\s\S]*<svg[^>]*>[\s\S]*刷新凭据[\s\S]*<svg[^>]*>[\s\S]*重新授权/
  )
})

test('channel concurrency aggregates bound channels, shows infinity for unlimited, and excludes disabled capacity', () => {
  const client = new QueryClient()
  const html = renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <OpenAIAccounts
          accounts={[
            {
              ...account,
              id: 1,
              usage,
              channels: [
                {
                  id: 1,
                  name: 'Active',
                  status: 1,
                  concurrency_used: 1,
                  concurrency_limit: 3,
                },
                {
                  id: 2,
                  name: 'Paused',
                  status: 2,
                  concurrency_used: 2,
                  concurrency_limit: 9,
                },
              ],
            },
            {
              ...account,
              id: 2,
              usage,
              channels: [
                {
                  id: 3,
                  name: 'Unlimited',
                  status: 1,
                  concurrency_used: 4,
                  concurrency_limit: 0,
                },
              ],
            },
          ]}
          models={[]}
          onAuthorize={() => {}}
        />
      </QueryClientProvider>
    </I18nextProvider>
  )
  assert.match(html, /并发.*3\/3/)
  assert.match(html, /并发.*4\/∞/)
})
