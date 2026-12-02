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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  Info,
  RefreshCw,
  Send,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from '@/components/ui/breadcrumb'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { StatusBadge } from '@/components/status-badge'
import { confirmDividend, getDividendPreview } from './api'
import { DividendGroupFilter } from './components/dividend-group-filter'
import {
  DividendSummary,
  DividendSummarySkeleton,
} from './components/dividend-summary'
import {
  DividendTable,
  DividendTableSkeleton,
} from './components/dividend-table'
import { auditMoney, auditTime, isBillingMonth, shiftBillingMonth } from './lib'
import type { DividendFilters, DividendPlan } from './types'

interface DividendPageProps {
  month: string
  onMonthChange?: (month: string) => void
}

export function DividendPage(props: DividendPageProps) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [filters, setFilters] = useState<DividendFilters>({})
  const [confirmation, setConfirmation] = useState<DividendPlan | null>(null)
  const queryKey = ['billing-audit', 'dividend', props.month, filters]

  const preview = useQuery({
    queryKey,
    queryFn: () => getDividendPreview(props.month, filters),
    placeholderData: (previous) => previous,
    refetchOnWindowFocus: false,
  })

  const plan = preview.data

  const issue = useMutation({
    mutationFn: confirmDividend,
    onSuccess: (paid) => {
      client.setQueryData(queryKey, paid)
      setConfirmation(null)
      void client.invalidateQueries({ queryKey: ['billing-audit'] })
    },
    onError: () => {
      setConfirmation(null)
      void preview.refetch()
    },
  })

  const paid = Boolean(plan?.paid_at)
  const busy =
    preview.isFetching || preview.isPlaceholderData || issue.isPending
  const recalculating = Boolean(plan) && preview.isFetching
  const groups = filters.excluded_groups ?? plan?.excluded_groups ?? []
  const users = filters.excluded_users ?? plan?.excluded_users ?? []
  const activeExcludedGroups = paid ? (plan?.excluded_groups ?? []) : groups
  const activeExcludedUsers = paid ? (plan?.excluded_users ?? []) : users

  const statusBadge = plan ? (
    paid ? (
      <StatusBadge
        copyable={false}
        size='md'
        variant='success'
        icon={CheckCircle2}
        label={t('dividend.statusPaid')}
      />
    ) : plan.recipients > 0 ? (
      <StatusBadge
        copyable={false}
        size='md'
        variant='info'
        label={t('dividend.statusDraft')}
      />
    ) : (
      <StatusBadge
        copyable={false}
        size='md'
        variant='neutral'
        label={t('dividend.statusUnavailable')}
      />
    )
  ) : null

  return (
    <SectionPageLayout>
      <SectionPageLayout.Breadcrumb>
        <Breadcrumb>
          <BreadcrumbList>
            <BreadcrumbItem>
              <BreadcrumbLink
                render={
                  <Link to='/billing-audit' search={{ month: props.month }} />
                }
              >
                {t('billingAudit.title')}
              </BreadcrumbLink>
            </BreadcrumbItem>
            <BreadcrumbSeparator />
            <BreadcrumbItem>
              <BreadcrumbPage>{t('dividend.title')}</BreadcrumbPage>
            </BreadcrumbItem>
          </BreadcrumbList>
        </Breadcrumb>
      </SectionPageLayout.Breadcrumb>

      <SectionPageLayout.Title>
        <span className='inline-flex flex-wrap items-center gap-2.5'>
          <span>{t('dividend.title')}</span>
          <span className='bg-muted text-muted-foreground rounded-md px-2 py-0.5 font-mono text-xs font-medium tabular-nums'>
            {props.month}
          </span>
          {statusBadge}
        </span>
      </SectionPageLayout.Title>

      <SectionPageLayout.Actions>
        {props.onMonthChange && (
          <div className='bg-background inline-flex items-center rounded-lg border p-0.5 shadow-2xs'>
            <Button
              type='button'
              variant='ghost'
              size='icon'
              aria-label={t('dividend.prevMonth')}
              onClick={() =>
                props.onMonthChange?.(shiftBillingMonth(props.month, -1))
              }
              className='size-8 cursor-pointer rounded-md'
            >
              <ChevronLeft className='size-4' aria-hidden='true' />
            </Button>
            <Input
              id='dividend-month'
              type='month'
              min='2000-01'
              max='9998-12'
              aria-label={t('billingAudit.month')}
              className='h-8 w-36 border-0 bg-transparent px-1.5 text-center font-mono text-sm shadow-none focus-visible:ring-0 sm:w-40'
              value={props.month}
              onChange={(event) => {
                const value = event.target.value
                if (isBillingMonth(value)) props.onMonthChange?.(value)
              }}
            />
            <Button
              type='button'
              variant='ghost'
              size='icon'
              aria-label={t('dividend.nextMonth')}
              onClick={() =>
                props.onMonthChange?.(shiftBillingMonth(props.month, 1))
              }
              className='size-8 cursor-pointer rounded-md'
            >
              <ChevronRight className='size-4' aria-hidden='true' />
            </Button>
          </div>
        )}

        <Button
          type='button'
          variant='outline'
          disabled={preview.isFetching}
          onClick={() => void preview.refetch()}
          className='cursor-pointer gap-1.5'
        >
          <RefreshCw
            className={cn('size-4', preview.isFetching && 'animate-spin')}
            aria-hidden='true'
          />
          <span className='hidden sm:inline'>{t('Refresh')}</span>
        </Button>

        {!paid && (
          <Button
            type='button'
            disabled={!plan?.recipients || busy || preview.isError}
            onClick={() => setConfirmation(plan ?? null)}
            className='cursor-pointer gap-1.5'
          >
            <Send className='size-4' aria-hidden='true' />
            {t('dividend.confirm')}
          </Button>
        )}
      </SectionPageLayout.Actions>

      <SectionPageLayout.Content>
        <div className='mx-auto flex w-full max-w-7xl flex-col gap-4 sm:gap-5'>
          {/* Initial Loading Skeleton */}
          {preview.isPending && !plan && (
            <>
              <DividendSummarySkeleton />
              <DividendTableSkeleton />
            </>
          )}

          {/* Full Error State when no data loaded */}
          {preview.isError && !plan && (
            <ErrorState
              title={t('billingAudit.loadFailed')}
              onRetry={() => void preview.refetch()}
            />
          )}

          {/* Contextual Alerts */}
          {plan && (
            <>
              {preview.isError && (
                <Alert variant='destructive' className='items-center'>
                  <AlertCircle className='size-4' aria-hidden='true' />
                  <AlertTitle>{t('billingAudit.loadFailed')}</AlertTitle>
                  <AlertDescription className='flex flex-wrap items-center justify-between gap-2'>
                    <span>{t('dividend.checkPreview')}</span>
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      onClick={() => void preview.refetch()}
                      className='cursor-pointer'
                    >
                      {t('Retry')}
                    </Button>
                  </AlertDescription>
                </Alert>
              )}

              {issue.isError && !paid && (
                <Alert variant='destructive'>
                  <AlertCircle className='size-4' aria-hidden='true' />
                  <AlertTitle>{t('dividend.confirm')}</AlertTitle>
                  <AlertDescription>
                    {t('dividend.checkPreview')}
                  </AlertDescription>
                </Alert>
              )}

              {paid && (
                <Alert
                  role='status'
                  className='border-success/30 bg-success/[0.08] text-foreground [&>svg]:text-success'
                >
                  <CheckCircle2 className='size-4' aria-hidden='true' />
                  <AlertTitle>
                    {t('dividend.paid', { time: auditTime(plan.paid_at) })}
                  </AlertTitle>
                  <AlertDescription>
                    {t('dividend.snapshotLocked')}
                  </AlertDescription>
                </Alert>
              )}

              {plan.logs_pending && (
                <Alert
                  role='status'
                  className='border-warning/40 bg-warning/[0.08] text-foreground [&>svg]:text-warning'
                >
                  <Clock className='size-4' aria-hidden='true' />
                  <AlertTitle>{t('dividend.logsPending')}</AlertTitle>
                  <AlertDescription className='mt-1'>
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      disabled={busy}
                      onClick={() => void preview.refetch()}
                      className='cursor-pointer'
                    >
                      {t('Retry')}
                    </Button>
                  </AlertDescription>
                </Alert>
              )}

              {!paid && !plan.recipients && !preview.isError && (
                <Alert
                  role='status'
                  className='border-border bg-muted/40 text-foreground [&>svg]:text-muted-foreground'
                >
                  <Info className='size-4' aria-hidden='true' />
                  <AlertTitle>{t('dividend.statusUnavailable')}</AlertTitle>
                  <AlertDescription>{t('dividend.noPayout')}</AlertDescription>
                </Alert>
              )}

              {/* 1. Financial KPI Strip + Formula */}
              <DividendSummary
                plan={plan}
                paid={paid}
                recalculating={recalculating}
              />

              {/* 2. Usage Group Exclusion Controls */}
              <DividendGroupFilter
                groups={plan.groups}
                excludedGroups={activeExcludedGroups}
                paid={paid}
                disabled={paid || busy}
                onToggleGroup={(group, excluded) =>
                  setFilters({
                    ...filters,
                    excluded_groups: excluded
                      ? [...groups, group]
                      : groups.filter((value) => value !== group),
                  })
                }
                onReset={() =>
                  setFilters({
                    ...filters,
                    excluded_groups: [],
                  })
                }
              />

              {/* 3. User Allocation Breakdown Table */}
              <DividendTable
                plan={plan}
                paid={paid}
                disabled={paid || busy}
                excludedUsers={activeExcludedUsers}
                onExclude={(id, excluded) =>
                  setFilters({
                    ...filters,
                    excluded_users: excluded
                      ? [...users, id]
                      : users.filter((value) => value !== id),
                  })
                }
                onResetUsers={() =>
                  setFilters({
                    ...filters,
                    excluded_users: [],
                  })
                }
              />
            </>
          )}
        </div>

        {/* Enhanced Financial Confirmation Dialog */}
        {confirmation && (
          <ConfirmDialog
            open
            onOpenChange={(open) => {
              if (!open && !issue.isPending) setConfirmation(null)
            }}
            title={t('dividend.confirm')}
            desc={t('dividend.confirmDetails', {
              month: confirmation.month,
              count: confirmation.recipients,
              amount: auditMoney(
                confirmation.distributed /
                  (Number(confirmation.quota_per_unit) || 1)
              ),
            })}
            confirmText={t('dividend.confirm')}
            isLoading={issue.isPending}
            handleConfirm={() => issue.mutate(confirmation)}
          >
            <div className='space-y-3'>
              <dl className='bg-muted/40 divide-border/60 divide-y rounded-lg border text-sm'>
                <div className='flex items-center justify-between px-3.5 py-2.5'>
                  <dt className='text-muted-foreground'>
                    {t('dividend.confirmSummaryMonth')}
                  </dt>
                  <dd className='font-mono font-medium tabular-nums'>
                    {confirmation.month}
                  </dd>
                </div>
                <div className='flex items-center justify-between px-3.5 py-2.5'>
                  <dt className='text-muted-foreground'>
                    {t('dividend.confirmSummaryRecipients')}
                  </dt>
                  <dd className='font-mono font-medium tabular-nums'>
                    {confirmation.recipients.toLocaleString()}
                  </dd>
                </div>
                <div className='flex items-center justify-between px-3.5 py-2.5'>
                  <dt className='text-muted-foreground'>
                    {t('dividend.confirmSummaryExclusions')}
                  </dt>
                  <dd className='text-xs font-medium tabular-nums'>
                    {t('dividend.confirmSummaryExclusionsValue', {
                      groups: confirmation.excluded_groups.length,
                      users: confirmation.excluded_users.length,
                    })}
                  </dd>
                </div>
                <div className='flex items-center justify-between px-3.5 py-2.5'>
                  <dt className='font-medium'>
                    {t('dividend.confirmSummaryTotal')}
                  </dt>
                  <dd className='text-success font-mono text-base font-bold tabular-nums'>
                    {auditMoney(
                      confirmation.distributed /
                        (Number(confirmation.quota_per_unit) || 1)
                    )}
                  </dd>
                </div>
              </dl>

              <div className='border-warning/35 bg-warning/[0.08] text-muted-foreground flex items-start gap-2 rounded-lg border px-3 py-2 text-xs'>
                <AlertTriangle
                  className='text-warning mt-0.5 size-3.5 shrink-0'
                  aria-hidden='true'
                />
                <span>{t('dividend.confirmIrreversible')}</span>
              </div>
            </div>
          </ConfirmDialog>
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
