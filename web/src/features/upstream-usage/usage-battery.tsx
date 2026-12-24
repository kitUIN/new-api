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
import { AlertTriangle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { remainingUsage, usageColor, usageTone } from './lib'
import { ResetCountdown } from './reset-countdown'
import type { GroupUsageAccount, UsageAccount } from './types'
import { UsageDetails } from './usage-details'

function AccountDetails(props: { accounts: GroupUsageAccount[] }) {
  const { t } = useTranslation()
  const [selected, setSelected] = useState<number | null>(null)
  const active =
    props.accounts.find((account) => account.id === selected) ??
    props.accounts[0]
  if (!active) return null
  const details = <UsageDetails account={active} baseURL={active.base_url} />
  if (props.accounts.length === 1) {
    return <div className='overflow-y-auto'>{details}</div>
  }

  // Different providers can use the same upstream account number.
  const ids = props.accounts.map((account) => account.account_id)
  const showLocalId = new Set(ids).size !== ids.length
  return (
    <Tabs
      className='min-h-0 gap-0'
      value={active.id}
      onValueChange={(value) => setSelected(Number(value))}
    >
      <div className='mx-4 mt-3 shrink-0 overflow-x-auto overflow-y-hidden'>
        <TabsList
          aria-label={t('upstreamUsage.details')}
          className='bg-metric-tile min-w-full group-data-horizontal/tabs:h-9'
        >
          {props.accounts.map((account) => (
            <TabsTrigger
              key={account.id}
              value={account.id}
              className='data-active:bg-popover dark:data-active:bg-popover flex-auto px-3 text-xs tabular-nums after:hidden data-active:font-semibold'
            >
              {account.name ? (
                <>
                  <span className='max-w-28 truncate' title={account.name}>
                    {account.name}
                  </span>
                  <span>#{account.account_id}</span>
                </>
              ) : (
                t('upstreamUsage.accountLabel', { id: account.account_id })
              )}
              {showLocalId && (
                <span className='text-muted-foreground'>· #{account.id}</span>
              )}
            </TabsTrigger>
          ))}
        </TabsList>
      </div>
      <TabsContent
        key={active.id}
        value={active.id}
        className='min-h-0 overflow-y-auto'
      >
        {details}
      </TabsContent>
    </Tabs>
  )
}

type UsageBatteryProps =
  | { inline: true; usage: NonNullable<UsageAccount['usage']> }
  | {
      accounts: GroupUsageAccount[]
      showResetCountdown?: boolean
      inline?: boolean
    }

export function UsageBattery(props: UsageBatteryProps) {
  const { t } = useTranslation()
  const accounts =
    'usage' in props
      ? [{ available: true, usage: props.usage }]
      : props.accounts
  const sevenDay = remainingUsage(accounts, 'seven_day')
  const fiveHour = remainingUsage(accounts, 'five_hour')
  if (sevenDay === null) return null
  const showCountdown =
    'accounts' in props && props.showResetCountdown && sevenDay === 0

  const indicator = showCountdown ? (
    <ResetCountdown accounts={props.accounts} />
  ) : (
    <>
      <span className={cn('relative mr-0.5 inline-flex', usageColor(sevenDay))}>
        <svg
          className='size-auto h-3.5 w-6'
          width='24'
          height='14'
          viewBox='0 0 24 14'
          fill='none'
          aria-hidden='true'
        >
          <rect
            x='1'
            y='2'
            width='19'
            height='10'
            rx='2'
            className='stroke-muted-foreground/45'
            strokeWidth='1'
          />
          <path
            d='M22 5v4'
            className='stroke-muted-foreground/45'
            strokeWidth='1'
            strokeLinecap='round'
          />
          <rect
            x='3'
            y='4'
            width={(15 * sevenDay) / 100}
            height='6'
            rx='1'
            fill='currentColor'
          />
        </svg>
        {fiveHour !== null && fiveHour < 100 && (
          <span
            className={cn(
              'bg-card absolute -right-1 -bottom-1 rounded-full',
              usageColor(fiveHour)
            )}
          >
            {fiveHour <= 0 ? (
              <AlertTriangle
                className='size-3'
                strokeWidth={1.5}
                aria-label={t('upstreamUsage.fiveHourExhausted')}
              />
            ) : (
              <svg
                className='size-3'
                width='12'
                height='12'
                viewBox='0 0 14 14'
                aria-label={t('upstreamUsage.fiveHourRemaining', {
                  percent: fiveHour.toFixed(1),
                })}
              >
                <circle
                  cx='7'
                  cy='7'
                  r='5'
                  fill='none'
                  stroke='currentColor'
                  strokeOpacity='.15'
                  strokeWidth='1.5'
                />
                <circle
                  cx='7'
                  cy='7'
                  r='5'
                  fill='none'
                  stroke='currentColor'
                  strokeWidth='1.5'
                  strokeLinecap='round'
                  pathLength='100'
                  strokeDasharray={`${fiveHour} 100`}
                  transform='rotate(-90 7 7)'
                />
              </svg>
            )}
          </span>
        )}
      </span>
      <span className='text-muted-foreground'>
        {Number(sevenDay.toFixed(1))}%
      </span>
    </>
  )

  if (props.inline) {
    return (
      <span
        className='inline-flex shrink-0 items-center gap-1.5 text-xs whitespace-nowrap tabular-nums'
        title={showCountdown ? undefined : t('upstreamUsage.batteryHint')}
      >
        {!showCountdown && (
          <span className='sr-only'>
            7d {t('upstreamUsage.remainingLabel')}:{' '}
          </span>
        )}
        {indicator}
      </span>
    )
  }

  const fiveHourTone = usageTone(fiveHour)
  const sevenDayTone = usageTone(sevenDay)

  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            variant='ghost'
            size='sm'
            className='h-7 cursor-pointer gap-1.5 px-1.5 text-xs tabular-nums'
            aria-label={
              showCountdown
                ? undefined
                : `${t('upstreamUsage.details')} · 7d ${Number(sevenDay.toFixed(1))}%`
            }
          />
        }
      >
        {indicator}
      </PopoverTrigger>
      <PopoverContent className='max-h-[min(var(--available-height),calc(100dvh-2rem))] w-[min(26.5rem,calc(100vw-2rem))] gap-0 overflow-hidden p-0 shadow-lg'>
        <div className='border-border/70 shrink-0 border-b px-4 pt-3.5 pb-3'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div className='flex min-w-0 items-center gap-2'>
              <PopoverTitle className='truncate text-sm font-semibold tracking-tight'>
                {t('upstreamUsage.details')}
              </PopoverTitle>
              {props.accounts.length > 1 && (
                <span className='bg-muted text-muted-foreground shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium tabular-nums'>
                  {t('upstreamUsage.accountCount', {
                    count: props.accounts.length,
                  })}
                </span>
              )}
            </div>
            <div className='flex shrink-0 items-center gap-2 font-mono text-xs tabular-nums'>
              {fiveHour !== null && (
                <span className='inline-flex items-baseline gap-1'>
                  <span className='text-muted-foreground text-[11px]'>5h</span>
                  <strong className={cn('font-semibold', fiveHourTone.text)}>
                    {Number(fiveHour.toFixed(1))}%
                  </strong>
                </span>
              )}
              {fiveHour !== null && (
                <span
                  className='bg-border h-3 w-px shrink-0'
                  aria-hidden='true'
                />
              )}
              <span className='inline-flex items-baseline gap-1'>
                <span className='text-muted-foreground text-[11px]'>7d</span>
                <strong className={cn('font-semibold', sevenDayTone.text)}>
                  {Number(sevenDay.toFixed(1))}%
                </strong>
              </span>
            </div>
          </div>
          <p className='text-muted-foreground mt-1 text-xs leading-relaxed text-pretty'>
            {t('upstreamUsage.batteryHint')}
          </p>
        </div>
        <AccountDetails accounts={props.accounts} />
      </PopoverContent>
    </Popover>
  )
}
