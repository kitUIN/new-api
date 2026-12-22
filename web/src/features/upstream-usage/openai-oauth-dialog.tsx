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
import { useId } from 'react'
import { Controller, FormProvider, useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Copy, ExternalLink } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { openWithConfirmation } from '@/lib/confirmed-navigation'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import {
  initialProxyID,
  openAIAccountsKey,
  proxiesKey,
  saveAccount,
  startAuthorization,
  type LocalAccount,
} from './openai-api'
import { accountInput, type AccountInput } from './openai-input'
import { OpenAIProxyChoice } from './openai-proxy-choice'

export function OpenAIOAuthDialog(props: {
  account?: LocalAccount
  onClose: () => void
  onSaved: (id: number) => void
}) {
  const { t } = useTranslation()
  const prefix = useId()
  const client = useQueryClient()
  const { copyToClipboard } = useCopyToClipboard()
  const form = useForm<AccountInput>({
    resolver: zodResolver(accountInput),
    defaultValues: {
      name: props.account?.name ?? '',
      disable_training: props.account?.disable_training ?? false,
      proxy_id: initialProxyID(props.account),
      proxy: '',
      input: '',
    },
  })
  const start = useMutation({
    mutationFn: startAuthorization,
    onSuccess: async ({ authorize_url }) => {
      form.resetField('input')
      await openWithConfirmation(authorize_url, '_blank', 'noopener,noreferrer')
    },
  })
  const save = useMutation({
    // Do not retain callback codes or proxy passwords in the mutation variables.
    mutationFn: () => saveAccount(form.getValues(), props.account?.id),
    gcTime: 0,
    onSuccess: ({ id }) => {
      void client.invalidateQueries({ queryKey: openAIAccountsKey })
      void client.invalidateQueries({ queryKey: proxiesKey })
      toast.success(t('openaiAccount.connected'))
      props.onSaved(id)
    },
  })
  const busy = start.isPending || save.isPending
  const url = start.data?.authorize_url
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) props.onClose()
      }}
    >
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>
            {props.account
              ? t('openaiAccount.reauthorize')
              : t('openaiAccount.add')}
          </DialogTitle>
          <DialogDescription>
            {t('openaiAccount.instructions')}
          </DialogDescription>
        </DialogHeader>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit(() => save.mutate())}
        >
          <fieldset className='space-y-4' disabled={busy}>
            <div className='space-y-1'>
              <label htmlFor={prefix + '-name'}>{t('Name')}</label>
              <Input
                id={prefix + '-name'}
                placeholder={t('openaiAccount.nameHint')}
                maxLength={128}
                {...form.register('name')}
              />
            </div>
            <FormProvider {...form}>
              <OpenAIProxyChoice account={props.account} />
            </FormProvider>
            <div className='flex items-center justify-between gap-4'>
              <label htmlFor={prefix + '-privacy'} className='text-sm'>
                {t('openaiAccount.disableTraining')}
              </label>
              <Controller
                control={form.control}
                name='disable_training'
                render={({ field }) => (
                  <Switch
                    id={prefix + '-privacy'}
                    checked={Boolean(field.value)}
                    onCheckedChange={field.onChange}
                    disabled={busy}
                  />
                )}
              />
            </div>
            <div className='flex flex-wrap gap-2'>
              <Button type='button' onClick={() => start.mutate()}>
                <ExternalLink aria-hidden='true' />
                {t('Open authorization page')}
              </Button>
              {url && (
                <Button
                  type='button'
                  variant='outline'
                  onClick={() => void copyToClipboard(url)}
                >
                  <Copy aria-hidden='true' />
                  {t('Copy authorization link')}
                </Button>
              )}
            </div>
            <div className='space-y-1'>
              <label htmlFor={prefix + '-url'}>{t('Callback URL')}</label>
              <Input
                id={prefix + '-url'}
                autoComplete='off'
                spellCheck={false}
                disabled={!url}
                placeholder={t(
                  'Paste the full callback URL (includes code & state)'
                )}
                {...form.register('input')}
              />
            </div>
          </fieldset>
          {Object.keys(form.formState.errors).length > 0 && (
            <p role='alert' className='text-destructive text-sm'>
              {form.formState.errors.input
                ? t('Paste the full callback URL (includes code & state)')
                : t('upstreamUsage.invalidForm')}
            </p>
          )}
          {save.isError && (
            <p role='alert' className='text-destructive text-sm'>
              {save.error.message}
            </p>
          )}
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              disabled={busy}
              onClick={props.onClose}
            >
              {t('Cancel')}
            </Button>
            <Button type='submit' disabled={busy || !url}>
              {save.isPending ? t('Loading...') : t('openaiAccount.finish')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
