import { useTranslation } from 'react-i18next'
import { TableCell, TableHead, TableRow } from '@/components/ui/table'
import { auditMoney } from '../lib'
import { TopUpsView } from './topups-view'

export function DailyTopUpsTable(props: { month: string }) {
  const { t } = useTranslation()
  return (
    <TopUpsView
      month={props.month}
      view='daily-topups'
      hint={t('billingAudit.dailyViewHint')}
      pageLabel={(summary) => t('billingAudit.dailyPage', summary)}
      columnCount={5}
      header={
        <>
          <TableHead>{t('billingAudit.billingDate')}</TableHead>
          <TableHead className='text-right'>
            {t('billingAudit.recordCount')}
          </TableHead>
          <TableHead className='text-right'>
            {t('billingAudit.totalReceived')}
          </TableHead>
          <TableHead className='text-right'>
            {t('billingAudit.totalRefunded')}
          </TableHead>
          <TableHead className='text-right'>
            {t('billingAudit.netRecharge')}
          </TableHead>
        </>
      }
      renderRow={(row) => (
        <TableRow key={row.date}>
          <TableCell className='tabular-nums'>
            {row.date}
            {row.unconverted_count > 0 && (
              <p className='text-muted-foreground mt-1 text-xs'>
                {t('billingAudit.unconvertedCount', {
                  count: row.unconverted_count,
                })}
              </p>
            )}
          </TableCell>
          <TableCell className='text-right tabular-nums'>
            {row.record_count}
          </TableCell>
          <TableCell className='text-right tabular-nums'>
            {auditMoney(row.received, 6)}
          </TableCell>
          <TableCell className='text-right tabular-nums'>
            {auditMoney(row.refunded, 6)}
          </TableCell>
          <TableCell className='text-right tabular-nums'>
            {auditMoney(row.net_recharge, 6)}
          </TableCell>
        </TableRow>
      )}
    />
  )
}
