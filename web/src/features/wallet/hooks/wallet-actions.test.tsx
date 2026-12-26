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
import { createInstance } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import { api } from '@/lib/api'
import { useAffiliate } from './use-affiliate'
import { useRedemption } from './use-redemption'

test('a committed redemption or transfer returns success without an extra balance request', async (t) => {
  const original = api.defaults.adapter
  const calls: string[] = []
  t.after(() => {
    api.defaults.adapter = original
  })
  api.defaults.adapter = async (config) => {
    calls.push(config.url ?? '')
    if (config.method !== 'post') throw new Error('balance unavailable')
    return {
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
      data: { success: true, data: 10 },
    }
  }
  let transfer!: ReturnType<typeof useAffiliate>['transferQuota']
  let redeem!: ReturnType<typeof useRedemption>['redeemCode']
  function Actions() {
    transfer = useAffiliate().transferQuota
    redeem = useRedemption().redeemCode
    return null
  }
  const i18n = createInstance()
  await i18n.init({ lng: 'en', resources: { en: { translation: {} } } })
  const client = new QueryClient()
  t.after(() => client.clear())
  renderToStaticMarkup(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <Actions />
      </I18nextProvider>
    </QueryClientProvider>
  )
  assert.equal(await transfer(1), true)
  assert.equal(await redeem('fixture'), true)
  assert.deepEqual(calls, ['/api/user/aff_transfer', '/api/user/topup'])
})
