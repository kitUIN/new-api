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
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { nanoid } from 'nanoid'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { getRefundQuote, requestWalletRefund } from '../../api'
import {
  refundAmountSchema,
  refundAmountToCents,
  refundMoney,
} from '../../lib/refund'
import { refreshRefundPendingCount } from '../../lib/refund-queries'

interface RefundDialogProps {
  targetUser: { id: number; username: string }
  onClose: () => void
  onSubmitted: () => void
}

export function RefundDialog(props: RefundDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const targetId = props.targetUser.id
  const targetTitle = t('walletRefund.forUser', {
    username: props.targetUser.username,
    id: targetId,
  })
  const [requestKey] = useState(() => nanoid())
  const [confirmedAmount, setConfirmedAmount] = useState<number | null>(null)
  const quote = useQuery({
    queryKey: ['wallet-refund-quote', userId, targetId],
    queryFn: () => getRefundQuote(targetId),
    staleTime: 0,
  })
  const maximum = quote.isSuccess ? quote.data.max_amount_cents : 0
  const form = useForm<{ amount: string }>({
    resolver: zodResolver(
      refundAmountSchema(maximum, t('walletRefund.invalidAmount'))
    ),
    defaultValues: { amount: '' },
  })
  const submit = useMutation({
    mutationFn: (cents: number) =>
      requestWalletRefund(cents, requestKey, targetId),
    retry: false,
    onSuccess: async () => {
      await Promise.all([
        refreshRefundPendingCount(queryClient),
        queryClient.invalidateQueries({ queryKey: ['wallet-history'] }),
        queryClient.invalidateQueries({ queryKey: ['wallet-refund-quote'] }),
      ])
      toast.success(t('walletRefund.submitted'))
      props.onSubmitted()
    },
    onError: (error: Error) =>
      toast.error(error.message || t('walletRefund.submitFailed')),
  })

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !submit.isPending) props.onClose()
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle className='wrap-anywhere'>{targetTitle}</DialogTitle>
          <DialogDescription>{t('walletRefund.rules')}</DialogDescription>
        </DialogHeader>
        <Alert>
          <AlertDescription>{t('walletRefund.originalRoute')}</AlertDescription>
        </Alert>
        {quote.isError && (
          <Alert variant='destructive'>
            <AlertDescription>{t('walletRefund.quoteFailed')}</AlertDescription>
            <Button variant='outline' onClick={() => void quote.refetch()}>
              {t('Retry')}
            </Button>
          </Alert>
        )}
        <form
          onSubmit={form.handleSubmit((values) =>
            setConfirmedAmount(refundAmountToCents(values.amount))
          )}
          className='flex flex-col gap-4'
        >
          <FieldGroup>
            <Field data-invalid={!!form.formState.errors.amount}>
              <FieldLabel htmlFor='wallet-refund-amount'>
                {t('walletRefund.amount')}
              </FieldLabel>
              <Input
                id='wallet-refund-amount'
                inputMode='decimal'
                autoComplete='off'
                aria-invalid={!!form.formState.errors.amount}
                disabled={quote.isFetching || submit.isPending || maximum <= 0}
                {...form.register('amount')}
              />
              <FieldError errors={[form.formState.errors.amount]} />
            </Field>
          </FieldGroup>
          <p className='text-muted-foreground text-sm'>
            {quote.isPending
              ? t('Loading...')
              : t('walletRefund.available', { amount: refundMoney(maximum) })}
          </p>
          <p className='text-muted-foreground text-sm'>
            {t('walletRefund.frozenAmount', {
              amount: refundMoney(quote.data?.frozen_amount_cents ?? 0),
            })}
          </p>
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              disabled={quote.isFetching || maximum <= 0 || submit.isPending}
              onClick={() =>
                form.setValue('amount', (maximum / 100).toFixed(2), {
                  shouldValidate: true,
                })
              }
            >
              {t('walletRefund.all')}
            </Button>
            <Button
              type='submit'
              disabled={quote.isFetching || maximum <= 0 || submit.isPending}
            >
              {t('walletRefund.next')}
            </Button>
          </DialogFooter>
        </form>
        <AlertDialog
          open={confirmedAmount !== null}
          onOpenChange={(open) => {
            if (!open && !submit.isPending) setConfirmedAmount(null)
          }}
        >
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle className='wrap-anywhere'>
                {targetTitle}
              </AlertDialogTitle>
              <AlertDialogDescription>
                {t('walletRefund.confirmBody', {
                  amount: refundMoney(confirmedAmount ?? 0),
                })}
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <Button
                variant='outline'
                disabled={submit.isPending}
                onClick={() => setConfirmedAmount(null)}
              >
                {t('Cancel')}
              </Button>
              <Button
                disabled={
                  submit.isPending ||
                  quote.isFetching ||
                  confirmedAmount === null ||
                  confirmedAmount > maximum
                }
                onClick={() => {
                  if (confirmedAmount !== null) submit.mutate(confirmedAmount)
                }}
              >
                {submit.isPending ? t('Processing...') : t('Confirm')}
              </Button>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </DialogContent>
    </Dialog>
  )
}
