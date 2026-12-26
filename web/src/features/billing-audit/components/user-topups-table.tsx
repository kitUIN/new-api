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
import { auditMoney } from '../lib'
import { BillingUser } from './billing-user'
import { TopUpsView } from './topups-view'

export function UserTopUpsTable(props: { month: string }) {
  const { t } = useTranslation()
  return (
    <TopUpsView
      month={props.month}
      view='user-topups'
      hint={t('billingAudit.userViewHint')}
      pageLabel={(summary) => t('billingAudit.userPage', summary)}
      columnCount={3}
      header={
        <>
          <TableHead>{t('User')}</TableHead>
          <TableHead className='text-right'>
            {t('billingAudit.totalReceived')}
          </TableHead>
          <TableHead className='text-right'>
            {t('billingAudit.totalRefunded')}
          </TableHead>
        </>
      }
      renderRow={(row) => (
        <TableRow key={row.user_id}>
          <TableCell>
            <BillingUser userId={row.user_id} user={row.user} />
            {row.unconverted_count > 0 && (
              <p className='text-muted-foreground mt-1 text-xs'>
                {t('billingAudit.unconvertedCount', {
                  count: row.unconverted_count,
                })}
              </p>
            )}
          </TableCell>
          <TableCell className='text-right tabular-nums'>
            {auditMoney(row.received, 6)}
          </TableCell>
          <TableCell className='text-right tabular-nums'>
            {auditMoney(row.refunded, 6)}
          </TableCell>
        </TableRow>
      )}
    />
  )
}
