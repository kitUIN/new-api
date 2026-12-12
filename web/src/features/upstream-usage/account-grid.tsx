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
import { useState } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { AccountGroupsDialog } from './account-groups-dialog'
import type { UsageAccount, UsageProvider } from './types'
import { UsageBattery } from './usage-battery'
import { UsageDetails } from './usage-details'

const pageSize = 12

export function AccountGrid(props: { provider: UsageProvider }) {
  const { t } = useTranslation()
  const [editing, setEditing] = useState<UsageAccount | null>(null)
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const keyword = search.trim().toLowerCase()
  const accounts = props.provider.accounts.filter(
    (account) =>
      !keyword ||
      account.name?.toLowerCase().includes(keyword) ||
      account.email?.toLowerCase().includes(keyword) ||
      String(account.id).includes(keyword) ||
      String(account.account_id).includes(keyword) ||
      account.usage?.seven_day?.window_id?.toLowerCase().includes(keyword)
  )
  const pages = Math.ceil(accounts.length / pageSize)
  const current = Math.min(page, pages)
  return (
    <>
      <div className='flex flex-wrap items-center gap-3'>
        <Input
          type='search'
          value={search}
          placeholder={t('upstreamUsage.search')}
          aria-label={t('upstreamUsage.search')}
          className='w-full sm:w-72'
          onChange={(event) => {
            setSearch(event.target.value)
            setPage(1)
          }}
        />
        <span className='text-muted-foreground text-xs' aria-live='polite'>
          {t('upstreamUsage.accountCount', { count: accounts.length })}
        </span>
        {pages > 1 && (
          <div className='ml-auto flex items-center gap-2 text-xs tabular-nums'>
            <Button
              variant='outline'
              size='icon-sm'
              disabled={current === 1}
              aria-label={t('Previous page')}
              onClick={() => setPage(current - 1)}
            >
              <ChevronLeft />
            </Button>
            {current} / {pages}
            <Button
              variant='outline'
              size='icon-sm'
              disabled={current === pages}
              aria-label={t('Next page')}
              onClick={() => setPage(current + 1)}
            >
              <ChevronRight />
            </Button>
          </div>
        )}
      </div>
      {!accounts.length && (
        <p className='text-muted-foreground py-8 text-center'>
          {t('No results found')}
        </p>
      )}
      <div className='grid grid-cols-[repeat(auto-fill,minmax(min(100%,23rem),1fr))] gap-4'>
        {accounts
          .slice((current - 1) * pageSize, current * pageSize)
          .map((account) => (
            <section
              key={account.id}
              className='bg-card flex min-w-0 flex-col overflow-hidden rounded-xl border shadow-xs'
            >
              <div className='text-muted-foreground flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5 text-xs tabular-nums'>
                <div className='flex flex-wrap gap-x-3'>
                  <span>
                    {t('upstreamUsage.localId')}{' '}
                    <strong className='text-foreground'>#{account.id}</strong>
                  </span>
                  <span>
                    {t('upstreamUsage.remoteId')} #{account.account_id}
                  </span>
                </div>
                <UsageBattery inline accounts={[account]} />
              </div>
              <div className='flex-1 px-4 py-3.5'>
                <UsageDetails account={account} variant='embedded' />
              </div>
              <footer className='flex items-center justify-between gap-2 border-t px-4 py-2'>
                <div className='flex min-w-0 flex-wrap gap-1'>
                  {account.groups.map((group) => (
                    <Badge
                      key={group}
                      variant='secondary'
                      className='max-w-full font-normal'
                    >
                      <span className='truncate'>{group}</span>
                    </Badge>
                  ))}
                  {!account.groups.length && (
                    <span className='text-muted-foreground text-xs'>
                      {t('upstreamUsage.noBinding')}
                    </span>
                  )}
                </div>
                <Button
                  size='sm'
                  variant='ghost'
                  onClick={() => setEditing(account)}
                >
                  {t('upstreamUsage.bindGroups')}
                </Button>
              </footer>
            </section>
          ))}
      </div>
      {editing && (
        <AccountGroupsDialog
          providerId={props.provider.id}
          account={editing}
          onClose={() => setEditing(null)}
        />
      )}
    </>
  )
}
