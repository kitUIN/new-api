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
import { PerformanceSummary, TopModelRates } from './performance-summary'

test('inline and panel metrics handle missing latency, zero success and the top five models identically', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  const models = Array.from({ length: 6 }, (_, i) => ({
    model_name: 'fixture-' + i,
    avg_latency_ms: 0,
    avg_ttft_ms: 0,
    avg_tps: i === 1 ? 40 : 0,
    success_rate: i === 1 ? 0 : 100,
  }))
  for (const inline of [false, true]) {
    const html = renderToStaticMarkup(
      <I18nextProvider i18n={i18n}>
        <PerformanceSummary models={models} inline={inline} loading={false} />
        <TopModelRates models={models} inline={inline} loading={false} />
      </I18nextProvider>
    )
    for (const text of [
      '>83.33%<',
      '>40.0 t/s<',
      '>—<',
      '>0.00%<',
      'fixture-4',
    ])
      assert.ok(html.includes(text), text)
    assert.ok(!html.includes('fixture-5'))
  }
})
