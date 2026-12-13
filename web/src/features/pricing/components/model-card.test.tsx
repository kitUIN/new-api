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
import type { PricingModel } from '../types'
import { ModelCard } from './model-card'

const BASE_MODEL: PricingModel = {
  id: 1,
  model_name: 'gpt-5.2-pro',
  description: 'High-precision reasoning model for complex workflows.',
  vendor_name: 'OpenAI',
  quota_type: 0,
  model_ratio: 1.25,
  completion_ratio: 4,
  cache_ratio: 0.1,
  enable_groups: ['default', 'vip', 'enterprise'],
  group_ratio: { default: 1, vip: 0.5, enterprise: 0.8 },
  supported_endpoint_types: ['openai', 'openai-response', 'anthropic'],
  tags: 'Vision,Reasoning,Coding',
}

async function renderCard(props: Parameters<typeof ModelCard>[0]) {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <ModelCard {...props} />
    </I18nextProvider>
  )
}

test('renders card with rounded theme surfaces, project badges, and compact prices', async () => {
  const html = await renderCard({
    model: BASE_MODEL,
    onClick: () => {},
  })

  assert.match(html, /bg-card/)
  assert.match(html, /rounded-xl/)
  assert.match(html, /gpt-5\.2-pro/)
  assert.match(html, /OpenAI/)
  assert.match(html, /vip/)
  assert.match(html, /\/ 1M/)
  assert.match(html, /\$1\.25/)
  assert.match(html, /\$5/)
  assert.match(html, /\$0\.125/)
  assert.match(html, /rounded-4xl/)
  assert.match(html, /Chat/)
  assert.match(html, /Response/)
  assert.match(html, /Vision/)
  assert.match(html, /\+5/)
  assert.match(html, /按量计费/)
})

test('renders performance strip and dynamic pricing badge cleanly', async () => {
  const html = await renderCard({
    model: {
      ...BASE_MODEL,
      billing_mode: 'tiered_expr',
      billing_expr: 'inputPrice=2; outputPrice=8',
    },
    perf: {
      avg_latency_ms: 850,
      avg_ttft_ms: 128,
      avg_tps: 64.5,
      success_rate: 99.95,
    },
    onClick: () => {},
  })

  assert.match(html, /动态计费/)
  assert.match(html, /首字耗时/)
  assert.match(html, /TTFT · 平均首字延迟: 128ms/)
  assert.match(html, />128ms</)
  assert.match(html, /850ms/)
  assert.match(html, /64\.5tps/)
  assert.match(html, /bg-emerald-500/)
  assert.match(html, /text-foreground/)
})

test('does not substitute latency for missing or unsampled TTFT', async () => {
  for (const ttft of [undefined, 0]) {
    const html = await renderCard({
      model: BASE_MODEL,
      perf: {
        avg_latency_ms: 1200,
        avg_tps: 10,
        success_rate: 0,
        avg_ttft_ms: ttft,
      },
      onClick: () => {},
    })
    assert.match(html, /TTFT · 平均首字延迟: —/)
    assert.match(html, /1\.20s/)
    assert.match(html, /成功率: 0\.00%/)
    assert.doesNotMatch(html, /TTFT · [^"<]*(?:NaN|undefined)/)
  }
})

test('renders per-request pricing cleanly', async () => {
  const html = await renderCard({
    model: {
      ...BASE_MODEL,
      model_name: 'gpt-image-1',
      quota_type: 1,
      model_price: 0.04,
      enable_groups: ['default'],
      group_ratio: { default: 1 },
      tags: '',
      supported_endpoint_types: ['image-generation'],
    },
    onClick: () => {},
  })

  assert.match(html, /\$0\.04/)
  assert.match(html, /按请求/)
  assert.match(html, /图片/)
})
