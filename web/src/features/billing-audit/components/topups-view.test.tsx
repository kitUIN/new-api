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
import { auditMoney } from '../lib'
import { TopUpsTable } from './topups-table'
import { UserTopUpsTable } from './user-topups-table'

test('order and user views preserve independent page counts and manual refund amounts', async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity, gcTime: Infinity } },
  })
  const month = '2026-12'
  const user = { display_name: 'Audit', username: 'viewer', qq_id: '' }
  const order = {
    id: 1,
    user_id: 2,
    user,
    trade_no: 'fixture-order',
    payment_method: 'admin_refund',
    billing_time: 1200,
    money: 0,
    manual_amount: '13.45',
    refunded_cents: 0,
  }
  client.setQueryData(['billing-audit', 'topups', month, 1], {
    items: [order],
    total: 20,
  })
  client.setQueryData(['billing-audit', 'user-topups', month, 1], {
    items: [
      {
        user_id: 2,
        user,
        received: '0',
        refunded: '14.567891',
        unconverted_count: 0,
      },
    ],
    total: 21,
  })
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  const render = (child: React.ReactNode) =>
    renderToStaticMarkup(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>{child}</QueryClientProvider>
      </I18nextProvider>
    )
  const orders = render(<TopUpsTable month={month} />)
  const users = render(<UserTopUpsTable month={month} />)
  client.clear()
  assert.ok(orders.includes('fixture-order'))
  assert.ok(orders.includes(auditMoney('13.45')))
  assert.ok(orders.includes('1 / 1 · 共 20 笔'))
  assert.ok(users.includes(auditMoney('14.567891', 6)))
  assert.ok(users.includes('1 / 2 · 共 21 位用户'))
  assert.ok(!users.includes('fixture-order'))
})
