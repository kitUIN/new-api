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
import type { LogOtherData } from '../../types'
import { RouteSection } from './route-section'

async function renderRoute(other: LogOtherData | null, isAdmin: boolean) {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <RouteSection
        other={other}
        group='backup'
        model='test-model'
        billed
        isAdmin={isAdmin}
      />
    </I18nextProvider>
  )
}

test('shows group decisions in order and restricts channel decisions to admins', async () => {
  const other: LogOtherData = {
    group_route: [
      { reason: 'combination', group: 'bundle' },
      { reason: 'unavailable', group: 'primary' },
      { reason: 'member', group: 'backup', rank: 2 },
    ],
    admin_info: {
      channel_route: [
        { reason: 'affinity', group: 'primary', channel: 24, priority: 0 },
        {
          reason: 'weighted',
          group: 'backup',
          channel: 25,
          priority: 0,
          candidates: 2,
          weight: 3,
          total_weight: 10,
        },
      ],
    },
  }
  const user = await renderRoute(other, false)
  assert.match(
    user,
    /bundle.*test-model.*primary.*跳过.*backup.*计费分组.*第 2 个候选成员/
  )
  assert.doesNotMatch(user, /渠道选择|#24|#25|权重|亲和性/)
  const admin = await renderRoute(other, true)
  assert.match(admin, /渠道选择.*#24.*亲和性.*#25.*优先级 0.*3 \/ 10/)
})

test('keeps a zero multiplier and never invents a decision for historical logs', async () => {
  const free = await renderRoute(
    {
      group_route: [
        { reason: 'auto_ratio', group: 'backup', rank: 1, ratio: 0 },
      ],
    },
    false
  )
  assert.match(free, /0×/)
  assert.equal(await renderRoute(null, true), '')
  const historical = await renderRoute({ group_combination: 'old' }, true)
  assert.match(historical, /old.*组合分组.*backup.*计费分组/)
  assert.doesNotMatch(historical, /按配置顺序|渠道选择/)
})
