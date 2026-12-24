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
import { Activity, BarChart3, Coins, WalletCards } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatQuota, formatTimestamp } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Skeleton } from '@/components/ui/skeleton'
import { expiryDuration, upcomingExpirations } from '../lib/temporary-quota'
import type { UserWalletData } from '../types'

interface WalletStatsCardProps {
  user: UserWalletData | null
  loading?: boolean
}

function TemporaryQuotaExpiry(props: Pick<WalletStatsCardProps, 'user'>) {
  const { t } = useTranslation()
  const now = props.user?.wallet_timestamp ?? 0
  const { lots, total } = upcomingExpirations(
    props.user?.temporary_lots ?? [],
    now
  )
  if (!total) return t('dividend.priority')

  return (
    <Popover>
      <Badge
        variant='outline'
        render={<PopoverTrigger openOnHover delay={150} />}
        className='h-auto max-w-full cursor-pointer border-amber-500/60 whitespace-normal text-amber-800 tabular-nums hover:bg-amber-500/10 dark:text-amber-300'
      >
        {t('temporary.expiringSoon', { amount: formatQuota(total) })}
      </Badge>
      <PopoverContent className='max-h-[min(22rem,var(--available-height))] max-w-[calc(100vw-2rem)] gap-0 p-3'>
        <PopoverTitle className='pb-2 text-sm'>
          {t('temporary.expiringWithinWeek')}
        </PopoverTitle>
        <ul className='divide-y overflow-y-auto text-xs tabular-nums'>
          {lots.map((lot) => {
            const duration = expiryDuration(lot.expires_at - now)
            return (
              <li
                key={`${lot.expires_at}:${lot.description}`}
                className='space-y-1 py-2 first:pt-0 last:pb-0'
              >
                <div className='font-medium'>
                  {t(duration.key, {
                    ...duration,
                    amount: formatQuota(lot.quota),
                  })}
                </div>
                <time
                  className='text-muted-foreground block'
                  dateTime={new Date(lot.expires_at * 1000).toISOString()}
                >
                  {formatTimestamp(lot.expires_at)}
                </time>
              </li>
            )
          })}
        </ul>
      </PopoverContent>
    </Popover>
  )
}

export function WalletStatsCard(props: WalletStatsCardProps) {
  const { t } = useTranslation()
  if (props.loading) {
    return (
      <div className='overflow-hidden rounded-lg border'>
        <div className='divide-border/60 grid grid-cols-2 divide-x sm:grid-cols-4'>
          {Array.from({ length: 4 }).map((_, i) => (
            <div key={i} className='px-3 py-3 sm:px-5 sm:py-4'>
              <Skeleton className='h-3.5 w-20' />
              <Skeleton className='mt-2 h-7 w-28' />
              <Skeleton className='mt-1.5 h-3.5 w-24' />
            </div>
          ))}
        </div>
      </div>
    )
  }

  const temporary =
    props.user?.temporary_quota ?? props.user?.dividend_quota ?? 0
  const ordinaryBalance = (props.user?.quota ?? 0) - temporary
  const negativeBalanceDescription = props.user?.allow_negative_balance ? (
    <>
      {t('dividend.ordinary', {
        amount: formatQuota(ordinaryBalance),
      })}
      <span className='text-amber-600 dark:text-amber-400'>
        {t('Negative balance limit')}{' '}
        {props.user.negative_balance_limit
          ? formatQuota(-props.user.negative_balance_limit)
          : t('Unlimited')}
      </span>
    </>
  ) : (
    t('dividend.ordinary', {
      amount: formatQuota(ordinaryBalance),
    })
  )
  const stats = [
    {
      label: t('Current Balance'),
      value: formatQuota(props.user?.quota ?? 0),
      description: negativeBalanceDescription,
      icon: WalletCards,
    },
    {
      label: t('dividend.balance'),
      value: formatQuota(temporary),
      description: <TemporaryQuotaExpiry user={props.user} />,
      icon: Coins,
    },
    {
      label: t('Total Usage'),
      value: formatQuota(props.user?.used_quota ?? 0),
      description: t('Total consumed quota'),
      icon: BarChart3,
    },
    {
      label: t('API Requests'),
      value: (props.user?.request_count ?? 0).toLocaleString(),
      description: t('Total requests made'),
      icon: Activity,
    },
  ]

  return (
    <div className='overflow-hidden rounded-lg border'>
      <div className='divide-border/60 grid grid-cols-2 divide-x sm:grid-cols-4'>
        {stats.map((item) => (
          <div key={item.label} className='px-3 py-3 sm:px-5 sm:py-4'>
            <div className='flex items-center gap-2'>
              <item.icon className='text-muted-foreground/60 size-3.5 shrink-0' />
              <div className='text-muted-foreground truncate text-xs font-medium tracking-wider uppercase'>
                {item.label}
              </div>
            </div>

            <div className='text-foreground mt-1.5 font-mono text-base font-bold tracking-tight break-all tabular-nums sm:mt-2 sm:text-2xl'>
              {item.value}
            </div>
            <div className='text-muted-foreground mt-1 text-xs'>
              {item.description}
            </div>
          </div>
        ))}
      </div>
    </div>
  )
}
