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
import {
  AlertCircle,
  ArrowDownLeft,
  Check,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  Filter,
  Hash,
  Layers,
  Link2,
  MessageSquareText,
  ReceiptText,
  RefreshCw,
  RotateCcw,
  Search,
  SearchX,
  Shield,
  SlidersHorizontal,
  User,
  X,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { StatusBadge } from '@/components/status-badge'
import { useBillingHistory } from '../../hooks/use-billing-history'
import { useRefundPendingCount } from '../../hooks/use-refund-pending-count'
import {
  formatTimestamp,
  getPaymentMethodName,
  getStatusConfig,
} from '../../lib/billing'
import { refundMoney } from '../../lib/refund'
import { getPaymentIcon } from '../../lib/ui'
import type { TopupRecord, TopupStatus } from '../../types'
import {
  BillingHistoryFilterForm,
  countActiveAdvancedFilters,
} from '../billing-history-filters'
import { RefundReviewActions } from './refund-review-dialog'

interface BillingHistoryDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onWalletChanged?: () => void
}

function getIconTileClass(isRefund: boolean, status: TopupStatus): string {
  if (isRefund) {
    switch (status) {
      case 'refund_success':
        return 'bg-success/10 text-success'
      case 'refund_failed':
        return 'bg-destructive/10 text-destructive'
      case 'refund_rejected':
        return 'bg-muted text-muted-foreground'
      default:
        return 'bg-warning/10 text-warning'
    }
  }
  switch (status) {
    case 'success':
      return 'bg-success/10 text-success'
    case 'pending':
    case 'frozen':
    case 'partially_refunded':
      return 'bg-warning/10 text-warning'
    case 'failed':
    case 'expired':
    case 'refunded':
      return 'bg-destructive/10 text-destructive'
    default:
      return 'bg-primary/10 text-primary'
  }
}

function getMoneyValueClass(isRefund: boolean, status: TopupStatus): string {
  if (isRefund) {
    switch (status) {
      case 'refund_success':
        return 'text-success'
      case 'refund_failed':
        return 'text-destructive'
      case 'refund_rejected':
        return 'text-muted-foreground line-through'
      default:
        return 'text-warning'
    }
  }
  if (status === 'failed' || status === 'expired') {
    return 'text-muted-foreground'
  }
  return 'text-foreground'
}

function isLivePendingStatus(status: TopupStatus): boolean {
  return (
    status === 'pending' ||
    status === 'refund_pending' ||
    status === 'refund_processing'
  )
}

interface OrderRecordCardProps {
  record: TopupRecord
  isAdmin: boolean
  completing: boolean
  copiedText: string | null
  onCopy: (text: string) => void
  onFilterByUser: (userId: string) => void
  onCompleteOrder: (record: TopupRecord) => void
  onWalletChanged?: () => void
}

function OrderRecordCard({
  record,
  isAdmin,
  completing,
  copiedText,
  onCopy,
  onFilterByUser,
  onCompleteOrder,
  onWalletChanged,
}: OrderRecordCardProps) {
  const { t } = useTranslation()
  const isRefund = record.record_type === 'refund'
  const statusConfig = getStatusConfig(record.status)
  const paymentChannel = record.provider_pay_type || record.payment_method
  const showCompleteTime =
    Boolean(record.complete_time) && record.complete_time !== record.create_time
  const userDisplay =
    record.display_name &&
    record.username &&
    record.display_name !== record.username
      ? `${record.display_name} (@${record.username})`
      : record.display_name || record.username || t('User ID')

  return (
    <article className='bg-card hover:bg-muted/25 relative overflow-hidden rounded-xl border p-3.5 transition-colors duration-200 sm:p-4'>
      {/* Top Row: Type Icon + Order Identity + Status Badge */}
      <div className='flex items-start justify-between gap-3'>
        <div className='flex min-w-0 flex-1 items-start gap-3'>
          <div
            className={cn(
              'mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-lg',
              getIconTileClass(isRefund, record.status)
            )}
          >
            {isRefund ? (
              <RotateCcw className='size-4' />
            ) : (
              <ArrowDownLeft className='size-4' />
            )}
          </div>

          <div className='min-w-0 flex-1 space-y-1'>
            <div className='flex min-w-0 flex-wrap items-center gap-1.5'>
              <Badge
                variant='secondary'
                className={cn(
                  'h-5 px-1.5 text-[11px] font-medium',
                  isRefund
                    ? 'bg-warning/12 text-warning'
                    : 'bg-primary/10 text-primary'
                )}
              >
                {isRefund ? t('Refund') : t('Top-up')}
              </Badge>
              <code className='text-foreground min-w-0 truncate font-mono text-xs font-medium sm:text-sm'>
                {record.trade_no}
              </code>
              <Button
                type='button'
                variant='ghost'
                size='icon-xs'
                aria-label={t('Copy')}
                title={t('Copy')}
                className='text-muted-foreground hover:text-foreground shrink-0 cursor-pointer'
                onClick={() => onCopy(record.trade_no)}
              >
                {copiedText === record.trade_no ? (
                  <Check className='text-success size-3' />
                ) : (
                  <Copy className='size-3' />
                )}
              </Button>
            </div>

            {/* Metadata Row: Timestamps + Admin User Pill */}
            <div className='text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 text-xs'>
              <span className='inline-flex items-center gap-1 tabular-nums'>
                <Clock className='size-3 shrink-0 opacity-75' />
                {formatTimestamp(record.create_time)}
              </span>

              {showCompleteTime && record.complete_time && (
                <span className='inline-flex items-center gap-1 tabular-nums'>
                  <CheckCircle2 className='text-success/80 size-3 shrink-0' />
                  {formatTimestamp(record.complete_time)}
                </span>
              )}

              {isAdmin && !!record.requested_by_admin_id && (
                <span>
                  {t('walletRefund.requestedByAdmin', {
                    id: record.requested_by_admin_id,
                  })}
                </span>
              )}
              {isAdmin && record.user_id != null && (
                <span className='bg-muted/70 border-border/60 inline-flex max-w-full items-center gap-1 rounded-full border py-0.5 pr-1 pl-2 text-[11px]'>
                  <button
                    type='button'
                    onClick={() => onCopy(String(record.user_id))}
                    title={`${t('Copy')}: ${record.user_id}`}
                    className='text-foreground hover:text-primary inline-flex max-w-[200px] cursor-pointer items-center gap-1 truncate transition-colors'
                  >
                    <User className='text-muted-foreground size-3 shrink-0' />
                    <span className='truncate font-medium'>{userDisplay}</span>
                    <span className='text-muted-foreground shrink-0 font-mono'>
                      #{record.user_id}
                    </span>
                    {copiedText === String(record.user_id) && (
                      <Check className='text-success size-3 shrink-0' />
                    )}
                  </button>
                  <button
                    type='button'
                    onClick={() => onFilterByUser(String(record.user_id))}
                    aria-label={`${t('Filter')} #${record.user_id}`}
                    title={`${t('Filter')}: ${userDisplay}`}
                    className='text-muted-foreground hover:bg-background hover:text-foreground inline-flex size-4 shrink-0 cursor-pointer items-center justify-center rounded-full transition-colors'
                  >
                    <Filter className='size-2.5' />
                  </button>
                </span>
              )}
            </div>
          </div>
        </div>

        <StatusBadge
          label={t(statusConfig.label)}
          variant={statusConfig.variant}
          size='md'
          pulse={isLivePendingStatus(record.status)}
          copyable={false}
          className='shrink-0'
        />
      </div>

      {/* Financial Metrics Surface */}
      <div className='bg-muted/40 mt-3 grid grid-cols-2 gap-x-4 gap-y-2.5 rounded-lg px-3 py-2.5 sm:grid-cols-3'>
        <div className='min-w-0 space-y-0.5'>
          <div className='text-muted-foreground text-[11px] font-medium'>
            {t('Payment Method')}
          </div>
          <div className='text-foreground flex items-center gap-1.5 text-sm font-medium'>
            {getPaymentIcon(paymentChannel, 'size-3.5 shrink-0')}
            <span className='truncate'>
              {getPaymentMethodName(paymentChannel, t)}
            </span>
          </div>
        </div>

        <div className='min-w-0 space-y-0.5'>
          <div className='text-muted-foreground text-[11px] font-medium'>
            {isRefund ? t('walletRefund.heldQuota') : t('Amount')}
          </div>
          <div className='text-foreground font-mono text-sm font-semibold tabular-nums'>
            {refundMoney(record.amount * 100)}
          </div>
        </div>

        <div className='border-border/50 col-span-2 min-w-0 space-y-0.5 border-t pt-2 sm:col-span-1 sm:border-t-0 sm:pt-0'>
          <div className='text-muted-foreground text-[11px] font-medium'>
            {isRefund ? t('walletRefund.amount') : t('Payment')}
          </div>
          <div
            className={cn(
              'font-mono text-sm font-semibold tabular-nums',
              getMoneyValueClass(isRefund, record.status)
            )}
          >
            {isRefund
              ? refundMoney(Math.round(record.money * 100))
              : formatNumber(record.money)}
          </div>
        </div>
      </div>

      {/* Reference Chips: Original Order (Refund) / Provider Trade No (Admin) */}
      {(isRefund && record.original_trade_no) ||
      (isAdmin && !isRefund && record.provider_trade_no) ? (
        <div className='text-muted-foreground mt-2.5 flex flex-wrap items-center gap-2 text-xs'>
          {isRefund && record.original_trade_no && (
            <div className='bg-muted/35 border-border/60 inline-flex max-w-full items-center gap-1.5 rounded-md border px-2 py-1'>
              <Link2 className='size-3 shrink-0' />
              <span className='truncate font-mono text-[11px]'>
                {t('walletRefund.originalOrder', {
                  order: record.original_trade_no,
                })}
              </span>
              <button
                type='button'
                onClick={() => onCopy(record.original_trade_no!)}
                aria-label={t('Copy')}
                className='text-muted-foreground hover:text-foreground shrink-0 cursor-pointer transition-colors'
              >
                {copiedText === record.original_trade_no ? (
                  <Check className='text-success size-3' />
                ) : (
                  <Copy className='size-3' />
                )}
              </button>
            </div>
          )}

          {isAdmin && !isRefund && record.provider_trade_no && (
            <div className='bg-muted/35 border-border/60 inline-flex max-w-full items-center gap-1.5 rounded-md border px-2 py-1'>
              <Hash className='size-3 shrink-0' />
              <span className='truncate font-mono text-[11px]'>
                {t('Provider')}: {record.provider_trade_no}
              </span>
              <button
                type='button'
                onClick={() => onCopy(record.provider_trade_no!)}
                aria-label={t('Copy')}
                className='text-muted-foreground hover:text-foreground shrink-0 cursor-pointer transition-colors'
              >
                {copiedText === record.provider_trade_no ? (
                  <Check className='text-success size-3' />
                ) : (
                  <Copy className='size-3' />
                )}
              </button>
            </div>
          )}
        </div>
      ) : null}

      {/* Review Notes */}
      {record.review_reason && (
        <div className='bg-muted/35 border-border/60 text-muted-foreground mt-2.5 flex items-start gap-2 rounded-lg border px-3 py-2 text-xs'>
          <MessageSquareText className='mt-0.5 size-3.5 shrink-0 opacity-80' />
          <div className='min-w-0 flex-1 space-y-0.5'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <span className='text-foreground/80 font-medium'>
                {t('walletRefund.reason')}
              </span>
              {record.review_time && record.review_time > 0 ? (
                <span className='text-[11px] tabular-nums'>
                  {formatTimestamp(record.review_time)}
                </span>
              ) : null}
            </div>
            <p className='break-words whitespace-pre-wrap'>
              {record.review_reason}
            </p>
          </div>
        </div>
      )}

      {/* Last Error Callout */}
      {record.last_error && (
        <div className='border-destructive/25 bg-destructive/5 text-destructive mt-2.5 flex items-start gap-2 rounded-lg border px-3 py-2 text-xs'>
          <AlertCircle className='mt-0.5 size-3.5 shrink-0' />
          <p className='min-w-0 flex-1 break-words'>{record.last_error}</p>
        </div>
      )}

      {/* Admin Refund Review Actions */}
      {isAdmin && isRefund && (
        <RefundReviewActions record={record} onChanged={onWalletChanged} />
      )}

      {/* Admin Pending Top-up Action */}
      {isAdmin && !isRefund && record.status === 'pending' && (
        <div className='border-border/60 mt-3 flex flex-wrap items-center justify-end gap-2 border-t pt-3'>
          <Button
            size='sm'
            variant='outline'
            onClick={() => onCompleteOrder(record)}
            disabled={completing}
            className='cursor-pointer gap-1.5'
          >
            <CheckCircle2 className='size-3.5' />
            {t('Complete Order')}
          </Button>
        </div>
      )}
    </article>
  )
}

export function BillingHistoryDialog({
  open,
  onOpenChange,
  onWalletChanged,
}: BillingHistoryDialogProps) {
  const { t } = useTranslation()
  const {
    records,
    total,
    page,
    pageSize,
    keyword,
    filters,
    loading,
    isRefreshing,
    completing,
    isAdmin,
    handlePageChange,
    handlePageSizeChange,
    handleSearch,
    handleCompleteOrder,
    handleFilters,
    handlePatchFilters,
    handleResetAll,
    error,
    refresh,
  } = useBillingHistory({ enabled: open })
  const pendingRefundCount = useRefundPendingCount()

  const [filtersOpen, setFiltersOpen] = useState(false)
  const [confirmRecord, setConfirmRecord] = useState<TopupRecord | null>(null)
  const { copyToClipboard, copiedText } = useCopyToClipboard({ notify: false })

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const activeAdvancedFilterCount = countActiveAdvancedFilters(filters)
  const recordTypeTab = filters.record_type || 'all'
  const hasAnyFilter =
    Boolean(keyword.trim()) ||
    Boolean(filters.record_type) ||
    activeAdvancedFilterCount > 0

  const handleConfirmComplete = async () => {
    if (!confirmRecord) return
    const success = await handleCompleteOrder(confirmRecord.trade_no)
    if (success) {
      setConfirmRecord(null)
      onWalletChanged?.()
    }
  }

  const handleRecordTypeTabChange = (value: unknown) => {
    const next = typeof value === 'string' ? value : 'all'
    handlePatchFilters({
      record_type: next === 'all' ? '' : next,
    })
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className='flex h-[min(860px,calc(100dvh-2rem))] max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 max-sm:h-dvh max-sm:w-screen max-sm:max-w-none max-sm:rounded-none sm:max-w-4xl'>
          {/* Header */}
          <DialogHeader className='border-border/80 shrink-0 border-b px-4 py-3.5 pr-12 sm:px-6 sm:py-4 sm:pr-14'>
            <div className='flex items-start gap-3'>
              <div className='bg-primary/10 text-primary ring-primary/15 flex size-9 shrink-0 items-center justify-center rounded-xl ring-1'>
                <ReceiptText className='size-4.5' />
              </div>
              <div className='min-w-0 flex-1 space-y-1'>
                <div className='flex flex-wrap items-center gap-2'>
                  <DialogTitle className='text-base font-semibold tracking-tight'>
                    {t('Order History')}
                  </DialogTitle>
                  {isAdmin && (
                    <Badge variant='secondary' className='gap-1 font-normal'>
                      <Shield className='size-3' />
                      {t('All users')}
                    </Badge>
                  )}
                  {!loading && total > 0 && (
                    <Badge
                      variant='outline'
                      className='text-muted-foreground font-mono text-[11px] tabular-nums'
                    >
                      {total.toLocaleString()}
                    </Badge>
                  )}
                  {isAdmin && pendingRefundCount > 0 && (
                    <button
                      type='button'
                      onClick={() =>
                        handlePatchFilters({ record_type: 'refund' })
                      }
                      className='bg-warning/15 text-warning border-warning/30 hover:bg-warning/25 inline-flex h-5 cursor-pointer items-center gap-1 rounded-full border px-2 text-xs font-medium transition-colors'
                    >
                      <span className='bg-warning size-1.5 animate-pulse rounded-full' />
                      {t('walletRefund.pendingCount', {
                        count: pendingRefundCount,
                      })}
                    </button>
                  )}
                </div>
                <DialogDescription className='text-xs sm:text-sm'>
                  {t('walletHistory.description')}
                </DialogDescription>
              </div>
            </div>
          </DialogHeader>

          {/* Controls + Scrollable List */}
          <div className='flex min-h-0 flex-1 flex-col gap-3 px-4 py-3.5 sm:px-6 sm:py-4'>
            {/* Segmented Type Tabs + Search + Filter & Refresh Controls */}
            <div className='flex flex-col gap-2.5'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <Tabs
                  value={recordTypeTab}
                  onValueChange={handleRecordTypeTabChange}
                >
                  <TabsList>
                    <TabsTrigger
                      value='all'
                      className='cursor-pointer gap-1.5 px-2.5 text-xs sm:text-sm'
                    >
                      <Layers className='size-3.5' />
                      {t('All')}
                    </TabsTrigger>
                    <TabsTrigger
                      value='topup'
                      className='cursor-pointer gap-1.5 px-2.5 text-xs sm:text-sm'
                    >
                      <ArrowDownLeft className='size-3.5' />
                      {t('Top-up')}
                    </TabsTrigger>
                    <TabsTrigger
                      value='refund'
                      className='cursor-pointer gap-1.5 px-2.5 text-xs sm:text-sm'
                    >
                      <RotateCcw className='size-3.5' />
                      {t('Refund')}
                      {isAdmin && pendingRefundCount > 0 && (
                        <span className='bg-warning/20 text-warning ml-0.5 inline-flex h-4 min-w-4 items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold tabular-nums'>
                          {pendingRefundCount}
                        </span>
                      )}
                    </TabsTrigger>
                  </TabsList>
                </Tabs>

                <div className='flex items-center gap-1.5'>
                  <Button
                    type='button'
                    variant={
                      filtersOpen || activeAdvancedFilterCount > 0
                        ? 'secondary'
                        : 'outline'
                    }
                    size='sm'
                    onClick={() => setFiltersOpen((prev) => !prev)}
                    aria-expanded={filtersOpen}
                    className='h-8 cursor-pointer gap-1.5'
                  >
                    <SlidersHorizontal className='size-3.5' />
                    <span>{t('Filter')}</span>
                    {activeAdvancedFilterCount > 0 && (
                      <span className='bg-primary text-primary-foreground inline-flex size-4 items-center justify-center rounded-full font-mono text-[10px] font-semibold tabular-nums'>
                        {activeAdvancedFilterCount}
                      </span>
                    )}
                  </Button>
                  <Button
                    type='button'
                    variant='outline'
                    size='icon'
                    onClick={() => void refresh()}
                    disabled={loading || isRefreshing}
                    aria-label={t('Refresh')}
                    title={t('Refresh')}
                    className='cursor-pointer'
                  >
                    <RefreshCw
                      className={cn('size-3.5', isRefreshing && 'animate-spin')}
                    />
                  </Button>
                </div>
              </div>

              {/* Search Input */}
              <div className='relative'>
                <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2' />
                <Input
                  placeholder={t('Search by order number...')}
                  value={keyword}
                  onChange={(e) => handleSearch(e.target.value)}
                  className='h-9 pr-9 pl-9'
                />
                {keyword && (
                  <button
                    type='button'
                    onClick={() => handleSearch('')}
                    aria-label={t('Clear')}
                    className='text-muted-foreground hover:text-foreground hover:bg-muted absolute top-1/2 right-2 inline-flex size-5 -translate-y-1/2 cursor-pointer items-center justify-center rounded-full transition-colors'
                  >
                    <X className='size-3.5' />
                  </button>
                )}
              </div>

              {/* Collapsible Advanced Filters & Active Filter Chips */}
              <BillingHistoryFilterForm
                isAdmin={isAdmin}
                filters={filters}
                open={filtersOpen}
                onOpenChange={setFiltersOpen}
                onApply={handleFilters}
                onPatchFilters={handlePatchFilters}
                channels={records.flatMap((record) => [
                  record.payment_method,
                  record.provider_pay_type ?? '',
                ])}
              />
            </div>

            {error && (
              <Alert variant='destructive' className='shrink-0'>
                <AlertCircle className='size-4' />
                <AlertDescription>
                  {error.message || t('Failed to load billing history')}
                </AlertDescription>
              </Alert>
            )}

            {/* Records List */}
            <ScrollArea className='-mr-3 min-h-32 flex-1 pr-3 sm:-mr-4 sm:pr-4'>
              {loading ? (
                <div className='space-y-3 pb-1'>
                  {Array.from({ length: 4 }).map((_, i) => (
                    <div key={i} className='rounded-xl border p-3.5 sm:p-4'>
                      <div className='flex items-start justify-between gap-3'>
                        <div className='flex flex-1 items-start gap-3'>
                          <Skeleton className='size-9 shrink-0 rounded-lg' />
                          <div className='flex-1 space-y-2'>
                            <Skeleton className='h-4 w-52 max-w-full' />
                            <Skeleton className='h-3 w-36' />
                          </div>
                        </div>
                        <Skeleton className='h-6 w-20 rounded-full' />
                      </div>
                      <div className='bg-muted/40 mt-3 grid grid-cols-2 gap-3 rounded-lg p-3 sm:grid-cols-3'>
                        <Skeleton className='h-8 w-full' />
                        <Skeleton className='h-8 w-full' />
                        <Skeleton className='col-span-2 h-8 w-full sm:col-span-1' />
                      </div>
                    </div>
                  ))}
                </div>
              ) : records.length === 0 ? (
                <div className='flex h-[280px] flex-col items-center justify-center px-4 text-center sm:h-[360px]'>
                  <div className='bg-muted/60 text-muted-foreground mb-3 flex size-12 items-center justify-center rounded-2xl'>
                    {hasAnyFilter ? (
                      <SearchX className='size-6' />
                    ) : (
                      <ReceiptText className='size-6' />
                    )}
                  </div>
                  <p className='text-foreground text-sm font-medium'>
                    {t('No billing records found')}
                  </p>
                  <p className='text-muted-foreground mt-1 max-w-xs text-xs'>
                    {hasAnyFilter
                      ? t('Try adjusting your search')
                      : t('Your transaction history will appear here')}
                  </p>
                  {hasAnyFilter && (
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      onClick={handleResetAll}
                      className='mt-4 cursor-pointer gap-1.5'
                    >
                      <RotateCcw className='size-3.5' />
                      {t('Clear filters')}
                    </Button>
                  )}
                </div>
              ) : (
                <div className='space-y-3 pb-1'>
                  {records.map((record) => (
                    <OrderRecordCard
                      key={`${record.record_type ?? 'topup'}-${record.id}`}
                      record={record}
                      isAdmin={isAdmin}
                      completing={completing}
                      copiedText={copiedText}
                      onCopy={copyToClipboard}
                      onFilterByUser={(userId) => {
                        handlePatchFilters({ user: userId })
                      }}
                      onCompleteOrder={setConfirmRecord}
                      onWalletChanged={onWalletChanged}
                    />
                  ))}
                </div>
              )}
            </ScrollArea>
          </div>

          {/* Pagination Footer */}
          {!loading && records.length > 0 && (
            <div className='bg-muted/30 border-border/80 flex shrink-0 flex-wrap items-center justify-between gap-3 border-t px-4 py-3 sm:px-6'>
              <div className='flex flex-wrap items-center gap-3'>
                <span className='text-muted-foreground text-xs tabular-nums sm:text-sm'>
                  {t('Showing')}{' '}
                  <span className='text-foreground font-medium'>
                    {(page - 1) * pageSize + 1}–
                    {Math.min(page * pageSize, total)}
                  </span>{' '}
                  {t('of')}{' '}
                  <span className='text-foreground font-medium'>{total}</span>
                </span>
                <Select
                  items={[
                    { value: '10', label: t('10 / page') },
                    { value: '20', label: t('20 / page') },
                    { value: '50', label: t('50 / page') },
                    { value: '100', label: t('100 / page') },
                  ]}
                  value={pageSize.toString()}
                  onValueChange={(value) =>
                    value !== null && handlePageSizeChange(parseInt(value, 10))
                  }
                >
                  <SelectTrigger className='bg-background h-8 w-[104px] text-xs'>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      <SelectItem value='10'>{t('10 / page')}</SelectItem>
                      <SelectItem value='20'>{t('20 / page')}</SelectItem>
                      <SelectItem value='50'>{t('50 / page')}</SelectItem>
                      <SelectItem value='100'>{t('100 / page')}</SelectItem>
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </div>

              <div className='flex items-center gap-1.5'>
                <Button
                  type='button'
                  variant='outline'
                  size='icon'
                  onClick={() => handlePageChange(page - 1)}
                  disabled={page <= 1}
                  aria-label='Previous page'
                  className='bg-background cursor-pointer'
                >
                  <ChevronLeft className='size-4' />
                </Button>
                <div className='text-muted-foreground min-w-[52px] text-center font-mono text-xs tabular-nums sm:text-sm'>
                  <span className='text-foreground font-medium'>{page}</span>
                  <span className='mx-1'>/</span>
                  <span>{totalPages}</span>
                </div>
                <Button
                  type='button'
                  variant='outline'
                  size='icon'
                  onClick={() => handlePageChange(page + 1)}
                  disabled={page >= totalPages}
                  aria-label='Next page'
                  className='bg-background cursor-pointer'
                >
                  <ChevronRight className='size-4' />
                </Button>
              </div>
            </div>
          )}
        </DialogContent>
      </Dialog>

      {/* Confirm Complete Order Dialog */}
      <AlertDialog
        open={!!confirmRecord}
        onOpenChange={(nextOpen) => !nextOpen && setConfirmRecord(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('Complete Order')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                'Are you sure you want to manually complete this order? The user will be credited with the corresponding quota.'
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>

          {confirmRecord && (
            <div className='bg-muted/40 border-border/70 space-y-2 rounded-lg border p-3 text-xs'>
              <div className='flex items-center justify-between gap-2'>
                <span className='text-muted-foreground'>
                  {t('billingAudit.order')}
                </span>
                <code className='text-foreground truncate font-mono font-medium'>
                  {confirmRecord.trade_no}
                </code>
              </div>
              {confirmRecord.user_id != null && (
                <div className='flex items-center justify-between gap-2'>
                  <span className='text-muted-foreground'>{t('User')}</span>
                  <span className='text-foreground truncate font-medium'>
                    {confirmRecord.display_name ||
                      confirmRecord.username ||
                      t('User ID')}{' '}
                    <span className='text-muted-foreground font-mono'>
                      #{confirmRecord.user_id}
                    </span>
                  </span>
                </div>
              )}
              <div className='flex items-center justify-between gap-2'>
                <span className='text-muted-foreground'>{t('Amount')}</span>
                <span className='text-foreground font-mono font-semibold tabular-nums'>
                  {refundMoney(confirmRecord.amount * 100)}
                </span>
              </div>
              <div className='flex items-center justify-between gap-2'>
                <span className='text-muted-foreground'>{t('Payment')}</span>
                <span className='text-foreground font-mono font-semibold tabular-nums'>
                  {formatNumber(confirmRecord.money)}
                </span>
              </div>
            </div>
          )}

          <AlertDialogFooter>
            <AlertDialogCancel disabled={completing}>
              {t('Cancel')}
            </AlertDialogCancel>
            <AlertDialogAction
              onClick={handleConfirmComplete}
              disabled={completing}
            >
              {completing ? t('Processing...') : t('Confirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
