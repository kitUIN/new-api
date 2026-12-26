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
import { useTranslation } from 'react-i18next'
import { TableCell, TableHead, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { auditMoney, auditTime } from '../lib'
import type { BillingTopUp } from '../types'
import { BillingUser } from './billing-user'
import { DailyTopUpsTable } from './daily-topups-table'
import { TopUpsView } from './topups-view'
import { UserTopUpsTable } from './user-topups-table'

function manualAmount(row: BillingTopUp): string {
  if (row.manual_amount !== undefined) return auditMoney(row.manual_amount)
  return row.original_amount ?? '—'
}

export function TopUpsTable(props: { month: string }) {
  const { t } = useTranslation()
  return (
    <section className='rounded-xl border p-4'>
      <Tabs defaultValue='orders'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <h3 className='font-semibold'>{t('billingAudit.topups')}</h3>
          <TabsList aria-label={t('billingAudit.topups')}>
            <TabsTrigger value='orders'>
              {t('billingAudit.orderView')}
            </TabsTrigger>
            <TabsTrigger value='users'>
              {t('billingAudit.userView')}
            </TabsTrigger>
            <TabsTrigger value='days'>
              {t('billingAudit.dailyView')}
            </TabsTrigger>
          </TabsList>
        </div>
        <TabsContent value='orders'>
          <TopUpOrdersTable key={props.month} month={props.month} />
        </TabsContent>
        <TabsContent value='users'>
          <UserTopUpsTable key={props.month} month={props.month} />
        </TabsContent>
        <TabsContent value='days'>
          <DailyTopUpsTable key={props.month} month={props.month} />
        </TabsContent>
      </Tabs>
    </section>
  )
}

function TopUpOrdersTable(props: { month: string }) {
  const { t } = useTranslation()
  return (
    <TopUpsView
      month={props.month}
      view='topups'
      hint={t('billingAudit.refundHint')}
      pageLabel={(summary) => t('billingAudit.page', summary)}
      columnCount={6}
      header={
        <>
          <TableHead>{t('billingAudit.order')}</TableHead>
          <TableHead>{t('User')}</TableHead>
          <TableHead>{t('billingAudit.paymentMethod')}</TableHead>
          <TableHead>{t('billingAudit.paidAt')}</TableHead>
          <TableHead className='text-right'>
            {t('billingAudit.received')}
          </TableHead>
          <TableHead className='text-right'>
            {t('billingAudit.refunded')}
          </TableHead>
        </>
      }
      renderRow={(row) => (
        <TableRow key={row.id}>
          <TableCell className='font-mono text-xs'>{row.trade_no}</TableCell>
          <TableCell>
            <BillingUser userId={row.user_id} user={row.user} />
          </TableCell>
          <TableCell>
            {row.payment_method === 'admin_recharge' &&
              t('billingAudit.adminRecharge')}
            {row.payment_method === 'admin_refund' &&
              t('billingAudit.adminRefund')}
            {row.payment_method !== 'admin_recharge' &&
              row.payment_method !== 'admin_refund' &&
              row.payment_method}
          </TableCell>
          <TableCell>{auditTime(row.billing_time)}</TableCell>
          <TableCell className='text-right tabular-nums'>
            {row.payment_method === 'admin_recharge'
              ? manualAmount(row)
              : auditMoney(row.money)}
          </TableCell>
          <TableCell className='text-right tabular-nums'>
            {row.payment_method === 'admin_refund'
              ? manualAmount(row)
              : auditMoney(row.refunded_cents / 100)}
          </TableCell>
        </TableRow>
      )}
    />
  )
}
