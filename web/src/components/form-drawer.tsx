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
import { type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Spinner } from '@/components/ui/spinner'
import {
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerHeaderClassName,
} from './drawer-layout'

type FormDrawerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: ReactNode
  description: ReactNode
  className?: string
  titleClassName?: string
  formId: string
  pending: boolean
  submitLabel?: ReactNode
  disablePointerDismissal?: boolean
  loading?: boolean
  loadingContent?: ReactNode
  loadFailed?: boolean
  onRetry?: () => void
  children: ReactNode
}

export function FormDrawer(props: FormDrawerProps) {
  const { t } = useTranslation()
  const canSubmit = !props.pending && !props.loading && !props.loadFailed
  return (
    <Sheet
      open={props.open}
      onOpenChange={(value) => {
        if (!props.pending) props.onOpenChange(value)
      }}
      disablePointerDismissal={props.disablePointerDismissal || props.pending}
    >
      <SheetContent
        className={sideDrawerContentClassName(props.className)}
        showCloseButton={!props.pending}
        aria-busy={props.pending || props.loading}
        onSubmitCapture={(event) => {
          if (!canSubmit) {
            event.preventDefault()
            event.stopPropagation()
          }
        }}
      >
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle className={props.titleClassName}>
            {props.title}
          </SheetTitle>
          <SheetDescription>{props.description}</SheetDescription>
        </SheetHeader>
        {props.loadFailed && (
          <div
            role='alert'
            className='flex flex-1 items-center justify-center gap-3'
          >
            {t('Failed to load')}
            {props.onRetry && (
              <Button type='button' variant='outline' onClick={props.onRetry}>
                {t('Retry')}
              </Button>
            )}
          </div>
        )}
        {!props.loadFailed && props.loading && (
          <div
            role='status'
            className='flex flex-1 items-center justify-center gap-2'
          >
            {props.loadingContent ?? (
              <>
                <Spinner />
                {t('Loading...')}
              </>
            )}
          </div>
        )}
        {!props.loadFailed && !props.loading && (
          <div className='contents' inert={props.pending}>
            {props.children}
          </div>
        )}
        <SheetFooter className={sideDrawerFooterClassName()}>
          <SheetClose
            disabled={props.pending}
            render={<Button type='button' variant='outline' />}
          >
            {t('Cancel')}
          </SheetClose>
          <Button form={props.formId} type='submit' disabled={!canSubmit}>
            {props.pending && <Spinner />}
            {props.pending
              ? t('Saving...')
              : (props.submitLabel ?? t('Save changes'))}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}
