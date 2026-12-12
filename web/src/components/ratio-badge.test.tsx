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
import type { TimedRatioSnapshot } from '@/lib/api'
import { RatioBadge } from './ratio-badge'

const TIMED_SNAPSHOT: TimedRatioSnapshot = {
  ratio: 0.5,
  original_ratio: 1,
  start: 1_760_000_000,
  end: 1_760_003_600,
  remark: 'Happy hour',
}

async function renderBadge(props: Parameters<typeof RatioBadge>[0]) {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <RatioBadge {...props} />
    </I18nextProvider>
  )
}

test('normal ratio renders a flat rounded-full chip without decorative icons', async () => {
  const html = await renderBadge({ ratio: 1.25 })
  assert.match(html, /1\.25x/)
  assert.match(html, /rounded-full/)
  assert.doesNotMatch(html, /<svg/)
})

test('timed ratio renders inline clock icon without floating corner positioning', async () => {
  const html = await renderBadge({
    displayRatio: 0.5,
    timed: TIMED_SNAPSHOT,
  })
  assert.match(html, /0\.5x/)
  assert.match(html, /lucide-clock/)
  assert.doesNotMatch(html, /lucide-crown/)
  assert.doesNotMatch(html, /\babsolute\b/)
  assert.match(html, /aria-label="0\.5x, 限时倍率"/)
})

test('subscription ratio renders inline crown icon without floating corner positioning', async () => {
  const html = await renderBadge({
    ratio: 1,
    displayRatio: 1.5,
    subscriptionRatio: 1.5,
  })
  assert.match(html, /1\.5x/)
  assert.match(html, /lucide-crown/)
  assert.doesNotMatch(html, /lucide-clock/)
  assert.doesNotMatch(html, /\babsolute\b/)
  assert.match(html, /aria-label="1\.5x, 正价订阅倍率: 1\.5x"/)
})

test('timed and subscription ratios combine into a flat split badge with both icons', async () => {
  const html = await renderBadge({
    ratio: 0.5,
    displayRatio: 0.75,
    timed: TIMED_SNAPSHOT,
    subscriptionRatio: 1.5,
    className: 'h-4.5 px-1.5 text-[11px]',
  })
  assert.match(html, /0\.75x/)
  assert.match(html, /lucide-clock/)
  assert.match(html, /lucide-crown/)
  assert.match(html, /px-0/)
  assert.doesNotMatch(html, /\babsolute\b/)
  assert.match(html, /aria-label="0\.75x, 限时倍率, 正价订阅倍率: 1\.5x"/)
})
