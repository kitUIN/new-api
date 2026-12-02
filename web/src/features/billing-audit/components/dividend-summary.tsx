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
import { Coins, Info, Layers, Loader2, TrendingUp, Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Skeleton } from '@/components/ui/skeleton'
import { auditMoney } from '../lib'
import type { DividendPlan } from '../types'

interface DividendSummaryProps {
  plan: DividendPlan
  paid: boolean
  recalculating: boolean
}

export function DividendSummarySkeleton() {
  return (
    <div className='bg-card overflow-hidden rounded-xl border'>
      <div className='divide-border/60 grid grid-cols-1 divide-y sm:grid-cols-2 sm:divide-x sm:divide-y lg:grid-cols-4 lg:divide-y-0'>
        {Array.from({ length: 4 }).map((_, index) => (
          <div key={index} className='px-4 py-4 sm:px-5 sm:py-5'>
            <Skeleton className='h-3.5 w-24' />
            <Skeleton className='mt-3 h-8 w-32' />
            <Skeleton className='mt-2 h-3.5 w-28' />
          </div>
        ))}
      </div>
      <div className='border-border/60 bg-muted/30 border-t px-4 py-2.5 sm:px-5'>
        <Skeleton className='h-3.5 w-2/3' />
      </div>
    </div>
  )
}

export function DividendSummary({
  plan,
  paid,
  recalculating,
}: DividendSummaryProps) {
  const { t } = useTranslation()
  const quotaPerUnit = Number(plan.quota_per_unit) || 1
  const money = (quota: number) => auditMoney(quota / quotaPerUnit)

  const profitValue = Number(plan.profit_usd)
  const hasPositiveProfit = Number.isFinite(profitValue) && profitValue > 0

  const totalUsageQuota = plan.users.reduce((sum, user) => sum + user.usage, 0)
  const eligiblePct =
    totalUsageQuota > 0
      ? `${((plan.eligible / totalUsageQuota) * 100).toFixed(1)}%`
      : '0.0%'

  const avgPayoutUsd =
    plan.recipients > 0
      ? Math.round((plan.distributed / plan.recipients / quotaPerUnit) * 100) /
        100
      : 0

  const totalActiveUsers = plan.users.length

  return (
    <section
      aria-label={t('dividend.title')}
      className='bg-card overflow-hidden rounded-xl border shadow-xs'
    >
      <dl className='divide-border/60 grid grid-cols-1 divide-y sm:grid-cols-2 sm:divide-x lg:grid-cols-4 lg:divide-y-0'>
        {/* 1. Monthly Profit */}
        <div className='flex flex-col justify-between px-4 py-4 sm:px-5 sm:py-5'>
          <dt className='text-muted-foreground flex items-center gap-2 text-xs font-medium tracking-wide'>
            <TrendingUp
              className={cn(
                'size-3.5 shrink-0',
                hasPositiveProfit ? 'text-success' : 'text-muted-foreground/70'
              )}
              aria-hidden='true'
            />
            <span className='truncate'>{t('billingAudit.profit')}</span>
          </dt>
          <dd
            className={cn(
              'mt-2 font-mono text-2xl font-bold tracking-tight tabular-nums',
              hasPositiveProfit ? 'text-foreground' : 'text-muted-foreground'
            )}
          >
            {auditMoney(plan.profit_usd)}
          </dd>
          <p
            className={cn(
              'mt-1.5 text-xs',
              hasPositiveProfit ? 'text-muted-foreground' : 'text-warning'
            )}
          >
            {hasPositiveProfit
              ? t('dividend.profitSource')
              : t('dividend.profitNonPositive')}
          </p>
        </div>

        {/* 2. Eligible Spending */}
        <div className='flex flex-col justify-between px-4 py-4 sm:px-5 sm:py-5'>
          <dt className='text-muted-foreground flex items-center gap-2 text-xs font-medium tracking-wide'>
            <Layers
              className='text-muted-foreground/70 size-3.5 shrink-0'
              aria-hidden='true'
            />
            <span className='truncate'>{t('dividend.eligible')}</span>
          </dt>
          <dd className='text-foreground mt-2 font-mono text-2xl font-bold tracking-tight tabular-nums'>
            {money(plan.eligible)}
          </dd>
          <p className='text-muted-foreground mt-1.5 text-xs tabular-nums'>
            {t('dividend.eligibleRatio', { percent: eligiblePct })}
          </p>
        </div>

        {/* 3. Recipients */}
        <div className='flex flex-col justify-between px-4 py-4 sm:px-5 sm:py-5'>
          <dt className='text-muted-foreground flex items-center gap-2 text-xs font-medium tracking-wide'>
            <Users
              className='text-muted-foreground/70 size-3.5 shrink-0'
              aria-hidden='true'
            />
            <span className='truncate'>{t('dividend.recipients')}</span>
          </dt>
          <dd className='text-foreground mt-2 flex items-baseline gap-1.5 font-mono text-2xl font-bold tracking-tight tabular-nums'>
            <span>{plan.recipients.toLocaleString()}</span>
            <span className='text-muted-foreground text-sm font-normal'>
              / {totalActiveUsers.toLocaleString()}
            </span>
          </dd>
          <p className='text-muted-foreground mt-1.5 text-xs tabular-nums'>
            {t('dividend.recipientsTotal', { total: totalActiveUsers })}
          </p>
        </div>

        {/* 4. Total Payout (Highlighted Primary Outcome) */}
        <div
          className={cn(
            'flex flex-col justify-between px-4 py-4 sm:px-5 sm:py-5',
            paid
              ? 'bg-success/[0.06] dark:bg-success/[0.09]'
              : 'bg-primary/[0.025] dark:bg-primary/[0.05]'
          )}
        >
          <dt className='text-muted-foreground flex items-center gap-2 text-xs font-medium tracking-wide'>
            <Coins
              className={cn(
                'size-3.5 shrink-0',
                paid || plan.distributed > 0
                  ? 'text-success'
                  : 'text-muted-foreground/70'
              )}
              aria-hidden='true'
            />
            <span className='truncate'>{t('dividend.total')}</span>
          </dt>
          <dd
            className={cn(
              'mt-2 font-mono text-2xl font-bold tracking-tight tabular-nums',
              plan.distributed > 0 ? 'text-success' : 'text-muted-foreground'
            )}
          >
            {money(plan.distributed)}
          </dd>
          <p className='text-muted-foreground mt-1.5 text-xs tabular-nums'>
            {plan.recipients > 0
              ? t('dividend.avgPayout', { amount: auditMoney(avgPayoutUsd) })
              : t('dividend.noPayout')}
          </p>
        </div>
      </dl>

      {/* Formula & live recalculation status footer */}
      <div className='border-border/60 bg-muted/30 flex flex-wrap items-center justify-between gap-2 border-t px-4 py-2.5 text-xs sm:px-5'>
        <div className='text-muted-foreground flex items-start gap-2 sm:items-center'>
          <Info
            className='mt-0.5 size-3.5 shrink-0 sm:mt-0'
            aria-hidden='true'
          />
          <span>{t('dividend.formula')}</span>
        </div>
        {recalculating && (
          <span
            role='status'
            className='text-muted-foreground inline-flex shrink-0 items-center gap-1.5 font-medium'
          >
            <Loader2 className='size-3.5 animate-spin' aria-hidden='true' />
            {t('dividend.recalculating')}
          </span>
        )}
      </div>
    </section>
  )
}
