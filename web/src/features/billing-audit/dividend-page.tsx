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
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Pencil,
  Plus,
  Clock,
  Info,
  RefreshCw,
  Send,
} from 'lucide-react'
import { nanoid } from 'nanoid'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDebounce } from '@/hooks/use-debounce'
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
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { StatusBadge } from '@/components/status-badge'
import { TemporaryQuotaFields } from '@/components/temporary-quota-fields'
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
import {
  auditTime,
  grantDateTime,
  grantMoney,
  grantPeriod,
  monthlyGrantPeriod,
} from './lib'
import type { DividendFilters, DividendPlan } from './types'

const amountSchema = z
  .string()
  .regex(/^\d{1,15}(\.\d{1,8})?$/)
  .refine((value) => Number(value) > 0)

const grantSchema = z
  .object({
    amount: z.string(),
    fullUsage: z.boolean(),
    description: z.string().trim().min(1).max(120),
    days: z
      .string()
      .regex(/^\d+$/)
      .refine((v) => Number(v) <= 36500),
    start: z.string(),
    end: z.string(),
  })
  .refine((v) => {
    const period = grantPeriod(v.start, v.end)
    return period.start_time < period.end_time
  })

function initialFields(month?: string) {
  return {
    amount: '',
    fullUsage: false,
    description: month ? '分红' : '',
    days: '0',
    ...(month ? monthlyGrantPeriod(month) : { start: '', end: '' }),
  }
}

export function DividendPage(props: { month?: string }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [month, setMonth] = useState(props.month)
  const [requestKey, setRequestKey] = useState(() => nanoid())
  const form = useForm({
    defaultValues: initialFields(props.month),
    resolver: zodResolver(grantSchema),
    mode: 'onChange',
  })
  const fields = form.watch()
  const automatic = Boolean(month) || fields.fullUsage
  const amount = useDebounce(fields.amount, 300)
  const description = useDebounce(fields.description, 300)
  const days = useDebounce(fields.days, 300)
  const editing =
    (!automatic && amount !== fields.amount) ||
    description !== fields.description ||
    days !== fields.days
  const validAmount = automatic || amountSchema.safeParse(fields.amount).success
  const valid = grantSchema.safeParse(fields).success && validAmount
  const [filters, setFilters] = useState<DividendFilters>({})
  const [confirmation, setConfirmation] = useState<DividendPlan | null>(null)
  const input = {
    ...filters,
    month,
    request_key: requestKey,
    ...grantPeriod(fields.start, fields.end),
    amount_usd: automatic ? '' : amount,
    full_usage: fields.fullUsage,
    description: description.trim(),
    valid_days: Number(days),
  }
  const queryKey = ['billing-audit', 'dividend', input]

  const preview = useQuery({
    queryKey,
    queryFn: () => getDividendPreview(input),
    enabled: valid && !editing,
    placeholderData: (previous) => {
      if (
        previous?.paid_at ||
        Boolean(previous?.full_usage) !== fields.fullUsage ||
        previous?.start_time !== input.start_time ||
        previous.end_time !== input.end_time
      )
        return undefined
      return previous
    },
    retry: false,
    refetchOnWindowFocus: false,
  })

  const plan = valid ? preview.data : undefined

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
    !valid ||
    editing ||
    preview.isFetching ||
    preview.isPlaceholderData ||
    issue.isPending
  const recalculating = Boolean(plan) && preview.isFetching
  const groups = filters.excluded_groups ?? plan?.excluded_groups ?? []
  const users = filters.excluded_users ?? plan?.excluded_users ?? []
  const models = filters.excluded_models ?? plan?.excluded_models ?? []
  const activeExcludedGroups = paid ? (plan?.excluded_groups ?? []) : groups
  const activeExcludedUsers = paid ? (plan?.excluded_users ?? []) : users

  function newGrant() {
    form.reset(initialFields())
    setMonth(undefined)
    setFilters({})
    issue.reset()
    setRequestKey(nanoid())
  }
  const status = plan?.recipients
    ? { variant: 'info' as const, label: t('dividend.statusDraft') }
    : { variant: 'neutral' as const, label: t('dividend.statusUnavailable') }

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
              <BreadcrumbPage>{t('dividend.balance')}</BreadcrumbPage>
            </BreadcrumbItem>
          </BreadcrumbList>
        </Breadcrumb>
      </SectionPageLayout.Breadcrumb>

      <SectionPageLayout.Title>
        <span className='inline-flex flex-wrap items-center gap-2.5'>
          <span>{t('dividend.balance')}</span>
          {month && (
            <span className='text-muted-foreground text-sm font-medium'>
              {month} · {t('dividend.title')}
            </span>
          )}
          {plan && (
            <span className='hidden sm:inline-flex'>
              <StatusBadge
                copyable={false}
                size='md'
                variant={paid ? 'success' : status.variant}
                label={paid ? t('dividend.statusPaid') : status.label}
              />
            </span>
          )}
        </span>
      </SectionPageLayout.Title>

      <SectionPageLayout.Actions>
        {paid && (
          <Button onClick={newGrant}>
            <Plus />
            {t('temporary.new')}
          </Button>
        )}
        {month && !paid && plan && (
          <Button
            variant='outline'
            aria-label={t('temporary.custom')}
            title={t('temporary.custom')}
            disabled={busy}
            onClick={() => {
              form.setValue('amount', plan.amount_usd)
              setFilters({ ...filters, excluded_groups: activeExcludedGroups })
              setMonth(undefined)
            }}
          >
            <Pencil />
            <span className='hidden sm:inline'>{t('temporary.custom')}</span>
          </Button>
        )}

        <Button
          type='button'
          variant='outline'
          disabled={busy}
          aria-label={t('Refresh')}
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
          <fieldset
            disabled={paid || issue.isPending}
            className='min-w-0 space-y-4 border-b pb-5'
          >
            <div className='grid gap-4 lg:grid-cols-3'>
              <div className='min-w-0 space-y-2'>
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <Label htmlFor='temporary-amount'>
                    {t('temporary.amount')} (USD)
                  </Label>
                  {!month && (
                    <Label className='gap-2 text-xs'>
                      <Switch
                        size='sm'
                        checked={fields.fullUsage}
                        disabled={paid || issue.isPending}
                        onCheckedChange={(checked) =>
                          form.setValue('fullUsage', checked)
                        }
                      />
                      {t('temporary.fullUsage')}
                    </Label>
                  )}
                </div>
                <Input
                  id='temporary-amount'
                  inputMode='decimal'
                  readOnly={automatic}
                  placeholder={automatic ? '—' : '0.00'}
                  value={automatic ? (plan?.amount_usd ?? '') : fields.amount}
                  onChange={(event) =>
                    form.setValue('amount', event.target.value)
                  }
                />
                {fields.fullUsage && !plan && (
                  <p className='text-muted-foreground text-xs'>
                    {t('temporary.fullUsageHint')}
                  </p>
                )}
              </div>
              <TemporaryQuotaFields
                description={
                  paid && plan ? plan.description : fields.description
                }
                days={paid && plan ? String(plan.valid_days) : fields.days}
                disabled={paid || issue.isPending}
                onDescriptionChange={(v) => form.setValue('description', v)}
                onDaysChange={(v) => form.setValue('days', v)}
              />
            </div>
            <div className='grid items-end gap-3 sm:grid-cols-2 lg:grid-cols-[17rem_17rem_auto]'>
              <div className='min-w-0 space-y-2'>
                <Label htmlFor='usage-from'>{t('temporary.from')}</Label>
                <Input
                  id='usage-from'
                  type='datetime-local'
                  step={1}
                  readOnly={!!month}
                  min='2000-01-01T00:00:00'
                  max={fields.end || '9998-12-31T23:59:59'}
                  {...form.register('start', {
                    onChange: () => setFilters({}),
                  })}
                />
              </div>
              <div className='min-w-0 space-y-2'>
                <Label htmlFor='usage-to'>{t('temporary.to')}</Label>
                <Input
                  id='usage-to'
                  type='datetime-local'
                  step={1}
                  readOnly={!!month}
                  min={fields.start || '2000-01-01T00:00:00'}
                  max='9998-12-31T23:59:59'
                  {...form.register('end', { onChange: () => setFilters({}) })}
                />
              </div>
              <span className='text-muted-foreground w-full py-2 text-xs sm:w-auto'>
                Asia/Shanghai
              </span>
            </div>
            {!valid && (
              <p role='status' className='text-muted-foreground text-sm'>
                {automatic
                  ? t('temporary.missingAutomatic')
                  : t('temporary.missing')}
              </p>
            )}
          </fieldset>
          {/* Initial Loading Skeleton */}
          {valid && preview.isPending && !plan && (
            <>
              <DividendSummarySkeleton />
              <DividendTableSkeleton />
            </>
          )}

          {/* Full Error State when no data loaded */}
          {valid && preview.isError && !plan && (
            <ErrorState
              title={t('billingAudit.loadFailed')}
              description={preview.error.message}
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

              <DividendGroupFilter
                models
                groups={plan.models}
                excludedGroups={paid ? plan.excluded_models : models}
                paid={paid}
                disabled={paid || busy}
                onToggleGroup={(name, excluded) =>
                  setFilters({
                    ...filters,
                    excluded_models: excluded
                      ? [...models, name]
                      : models.filter((item) => item !== name),
                  })
                }
                onReset={() => setFilters({ ...filters, excluded_models: [] })}
              />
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
              count: confirmation.recipients,
              amount: grantMoney(confirmation.distributed),
            })}
            confirmText={t('dividend.confirm')}
            isLoading={issue.isPending}
            handleConfirm={() => issue.mutate(confirmation)}
          >
            <div className='space-y-3'>
              <dl className='bg-muted/40 divide-border/60 divide-y rounded-lg border text-sm'>
                <div className='flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5'>
                  <dt className='text-muted-foreground'>
                    {t('dividend.confirmSummaryMonth')}
                    <span className='block text-xs'>Asia/Shanghai</span>
                  </dt>
                  <dd className='text-right font-mono font-medium tabular-nums'>
                    {grantDateTime(confirmation.start_time).replace('T', ' ')}
                    <br />
                    {grantDateTime(confirmation.end_time - 1).replace('T', ' ')}
                  </dd>
                </div>
                <div className='flex items-center justify-between gap-3 px-3.5 py-2.5'>
                  <dt className='text-muted-foreground shrink-0'>
                    {t('temporary.description')}
                  </dt>
                  <dd className='break-all'>{confirmation.description}</dd>
                </div>
                <div className='flex items-center justify-between gap-3 px-3.5 py-2.5'>
                  <dt className='text-muted-foreground'>
                    {t('temporary.validity')}
                  </dt>
                  <dd>{confirmation.valid_days || t('temporary.unlimited')}</dd>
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
                      models: confirmation.excluded_models.length,
                      users: confirmation.excluded_users.length,
                    })}
                  </dd>
                </div>
                <div className='flex items-center justify-between px-3.5 py-2.5'>
                  <dt className='font-medium'>
                    {t('dividend.confirmSummaryTotal')}
                    {confirmation.full_usage && (
                      <span className='text-muted-foreground block text-xs'>
                        {t('temporary.fullUsage')}
                      </span>
                    )}
                  </dt>
                  <dd className='text-success font-mono text-base font-bold tabular-nums'>
                    {grantMoney(confirmation.distributed)}
                  </dd>
                </div>
              </dl>

              <div className='border-warning/35 bg-warning/[0.08] text-muted-foreground flex items-start gap-2 rounded-lg border px-3 py-2 text-xs'>
                <AlertTriangle
                  className='text-warning mt-0.5 size-3.5 shrink-0'
                  aria-hidden='true'
                />
                <span>
                  {month
                    ? t('dividend.confirmIrreversible')
                    : t('temporary.irreversible')}
                </span>
              </div>
            </div>
          </ConfirmDialog>
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
