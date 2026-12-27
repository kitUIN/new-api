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
import { getRequestBodyEncoding } from '../lib/request-body'
import type { LogOtherData } from '../types'
import { RequestBodyCell } from './request-body-cell'

async function renderBody(other: LogOtherData) {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  const client = new QueryClient({
    defaultOptions: { queries: { enabled: false } },
  })
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <RequestBodyCell other={other} />
      </QueryClientProvider>
    </I18nextProvider>
  )
}

test('raw body with audio and images marks a settled traffic fee', async () => {
  const html = await renderBody({
    client_request_body: {
      encoding: 'zstd',
      size: 1000,
      raw_size: 20 * 1024 ** 2,
      image_count: 1,
      audio_count: 2,
    },
    traffic_fee: {
      free_mib: 15,
      billable_mib: 5,
      usd_per_mib: 0.001,
      quota: 2500,
    },
  })
  assert.match(html, /20.00 MiB/)
  assert.match(html, /流量费/)
  assert.match(html, /图片数量: 1/)
  assert.match(html, /音频数量: 2/)
  assert.match(html, /lucide-circle-dollar-sign/)
})

test('size alone never implies a fee or audio in a legacy log', async () => {
  const html = await renderBody({
    client_request_body: { encoding: 'identity', size: 40 * 1024 ** 2 },
  })
  assert.doesNotMatch(html, /流量费|音频数量|lucide-circle-dollar-sign/)
})

test('WS frame compression takes precedence over the HTTP encoding', () => {
  const upstream = { encoding: 'identity', size: 4981111, ws_deflate: true }
  assert.equal(getRequestBodyEncoding(upstream), 'permessage-deflate')
  assert.equal(
    getRequestBodyEncoding({ ...upstream, ws_deflate: false }),
    'identity'
  )
  assert.equal(getRequestBodyEncoding({ encoding: 'zstd' }), 'zstd')
  assert.equal(getRequestBodyEncoding(undefined), undefined)
})
