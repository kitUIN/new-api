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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  CheckCheck,
  CheckCircle2,
  Info,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Textarea } from '@/components/ui/textarea'
import { reviewWalletRefund } from '../../api'
import { getPaymentMethodName } from '../../lib/billing'
import { refundMoney } from '../../lib/refund'
import { refreshRefundPendingCount } from '../../lib/refund-queries'
import type { RefundReviewAction, TopupRecord } from '../../types'

interface RefundReviewActionsProps {
  record: TopupRecord
  onChanged?: () => void
}

function getActionButtonMeta(choice: RefundReviewAction) {
  switch (choice) {
    case 'approve':
      return {
        variant: 'default' as const,
        icon: CheckCircle2,
        className: 'cursor-pointer gap-1.5',
      }
    case 'reject':
      return {
        variant: 'destructive' as const,
        icon: XCircle,
        className: 'cursor-pointer gap-1.5',
      }
    case 'resolve_success':
      return {
        variant: 'outline' as const,
        icon: CheckCheck,
        className:
          'border-success/40 text-success hover:bg-success/10 hover:text-success cursor-pointer gap-1.5',
      }
    case 'resolve_failed':
      return {
        variant: 'outline' as const,
        icon: AlertTriangle,
        className:
          'border-warning/40 text-warning hover:bg-warning/10 hover:text-warning cursor-pointer gap-1.5',
      }
  }
}

export function RefundReviewActions(props: RefundReviewActionsProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [action, setAction] = useState<RefundReviewAction | null>(null)
  const [reason, setReason] = useState('')
  const review = useMutation({
    mutationFn: (chosen: RefundReviewAction) =>
      reviewWalletRefund(props.record.id, chosen, reason),
    retry: false,
    onSuccess: () => {
      toast.success(t('walletRefund.reviewed'))
      setAction(null)
      props.onChanged?.()
    },
    onError: (error: Error) => toast.error(error.message),
    onSettled: () => {
      void refreshRefundPendingCount(queryClient)
      void queryClient.invalidateQueries({ queryKey: ['wallet-history'] })
      void queryClient.invalidateQueries({ queryKey: ['wallet-refund-quote'] })
    },
  })

  const canReview = ['refund_pending', 'refund_failed'].includes(
    props.record.status
  )
  const canResolve = props.record.can_reconcile
  const labels: Record<RefundReviewAction, string> = {
    approve: t('walletRefund.approve'),
    reject: t('walletRefund.reject'),
    resolve_success: t('walletRefund.resolveSuccess'),
    resolve_failed: t('walletRefund.resolveFailed'),
  }
  const actions: RefundReviewAction[] = []
  if (canReview) actions.push('reject', 'approve')
  if (canResolve) actions.push('resolve_failed', 'resolve_success')
  if (!actions.length) return null

  const reconciling =
    action === 'resolve_success' || action === 'resolve_failed'
  const formattedRefundAmount = refundMoney(
    Math.round(props.record.money * 100)
  )
  const userDisplay =
    props.record.display_name || props.record.username || t('User ID')

  return (
    <>
      <div className='border-border/60 mt-3 flex flex-wrap items-center justify-end gap-2 border-t pt-3'>
        {actions.map((choice) => {
          const meta = getActionButtonMeta(choice)
          const Icon = meta.icon
          return (
            <Button
              key={choice}
              size='sm'
              variant={meta.variant}
              className={meta.className}
              onClick={() => {
                setReason('')
                setAction(choice)
              }}
            >
              <Icon className='size-3.5' />
              {labels[choice]}
            </Button>
          )
        })}
      </div>

      <Dialog
        open={action !== null}
        onOpenChange={(open) => {
          if (!open && !review.isPending) setAction(null)
        }}
      >
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>{action && labels[action]}</DialogTitle>
            <DialogDescription>
              {t('walletRefund.reviewConfirm', {
                order: props.record.trade_no,
                amount: formattedRefundAmount,
              })}
            </DialogDescription>
          </DialogHeader>

          <div className='bg-muted/40 border-border/70 space-y-2 rounded-lg border p-3 text-xs'>
            <div className='flex items-center justify-between gap-2'>
              <span className='text-muted-foreground'>
                {t('billingAudit.order')}
              </span>
              <code className='text-foreground truncate font-mono font-medium'>
                {props.record.trade_no}
              </code>
            </div>
            {props.record.user_id != null && (
              <div className='flex items-center justify-between gap-2'>
                <span className='text-muted-foreground'>{t('User')}</span>
                <span className='text-foreground truncate font-medium'>
                  {userDisplay}{' '}
                  <span className='text-muted-foreground font-mono'>
                    #{props.record.user_id}
                  </span>
                </span>
              </div>
            )}
            <div className='flex items-center justify-between gap-2'>
              <span className='text-muted-foreground'>
                {t('Payment Method')}
              </span>
              <span>
                {getPaymentMethodName(
                  props.record.provider_pay_type || props.record.payment_method,
                  t
                )}
              </span>
            </div>
            <div className='flex items-center justify-between gap-2'>
              <span className='text-muted-foreground'>
                {t('walletRefund.heldQuota')}
              </span>
              <span className='text-foreground font-mono font-semibold tabular-nums'>
                {refundMoney(props.record.amount * 100)}
              </span>
            </div>
            <div className='flex items-center justify-between gap-2'>
              <span className='text-muted-foreground'>
                {t('walletRefund.amount')}
              </span>
              <span className='text-warning font-mono font-semibold tabular-nums'>
                {formattedRefundAmount}
              </span>
            </div>
          </div>

          <Alert
            className={cn(
              reconciling
                ? 'border-warning/30 bg-warning/5 text-warning'
                : 'bg-muted/30'
            )}
          >
            {reconciling ? (
              <AlertTriangle className='size-4' />
            ) : (
              <Info className='size-4' />
            )}
            <AlertDescription className='text-xs'>
              {reconciling
                ? t('walletRefund.reconcileHint')
                : t('walletRefund.reviewHint')}
            </AlertDescription>
          </Alert>

          <FieldGroup>
            <Field>
              <div className='flex items-center justify-between gap-2'>
                <FieldLabel htmlFor='refund-review-reason'>
                  {reconciling
                    ? t('walletRefund.evidence')
                    : t('walletRefund.reason')}
                </FieldLabel>
                <span className='text-muted-foreground font-mono text-[11px] tabular-nums'>
                  {reason.length}/300
                </span>
              </div>
              <Textarea
                id='refund-review-reason'
                rows={3}
                value={reason}
                maxLength={300}
                onChange={(event) => setReason(event.target.value)}
                disabled={review.isPending}
              />
            </Field>
          </FieldGroup>

          <DialogFooter>
            <Button
              variant='outline'
              disabled={review.isPending}
              onClick={() => setAction(null)}
              className='cursor-pointer'
            >
              {t('Cancel')}
            </Button>
            <Button
              variant={action === 'reject' ? 'destructive' : 'default'}
              disabled={
                review.isPending || (reconciling && reason.trim().length < 5)
              }
              onClick={() => {
                if (action) review.mutate(action)
              }}
              className='cursor-pointer'
            >
              {review.isPending ? t('Processing...') : t('Confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
