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
import { type ReactNode, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableCell,
} from '@/components/ui/table'
import { CompactPagination } from '@/components/compact-pagination'
import { TOP_UP_PAGE_SIZE, getBillingTopUps, type TopUpRows } from '../api'

type TopUpsViewProps<View extends keyof TopUpRows> = {
  month: string
  view: View
  hint: string
  pageLabel: (summary: { page: number; pages: number; count: number }) => string
  header: ReactNode
  columnCount: number
  renderRow: (item: TopUpRows[View]) => ReactNode
}

export function TopUpsView<View extends keyof TopUpRows>(
  props: TopUpsViewProps<View>
) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const query = useQuery({
    queryKey: ['billing-audit', props.view, props.month, page],
    queryFn: () => getBillingTopUps(props.view, props.month, page),
  })
  const pages = Math.max(
    1,
    Math.ceil((query.data?.total ?? 0) / TOP_UP_PAGE_SIZE)
  )
  return (
    <div>
      <p className='text-muted-foreground my-2 text-sm'>{props.hint}</p>
      {query.isPending && <p role='status'>{t('Loading...')}</p>}
      {query.isError && (
        <div role='alert'>
          {t('billingAudit.loadFailed')}{' '}
          <Button
            type='button'
            variant='outline'
            onClick={() => void query.refetch()}
          >
            {t('Retry')}
          </Button>
        </div>
      )}
      {query.data && (
        <>
          <Table>
            <TableHeader>
              <TableRow>{props.header}</TableRow>
            </TableHeader>
            <TableBody>
              {query.data.items.map(props.renderRow)}
              {!query.data.items.length && (
                <TableRow>
                  <TableCell
                    colSpan={props.columnCount}
                    className='text-muted-foreground py-8 text-center'
                  >
                    {t('billingAudit.noTopups')}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
          <CompactPagination
            page={page}
            pageCount={pages}
            onPageChange={setPage}
            className='mt-3 justify-end text-sm'
            label={props.pageLabel({ page, pages, count: query.data.total })}
          />
        </>
      )}
    </div>
  )
}
