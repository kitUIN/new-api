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
import { useCallback, useId, useState } from 'react'
import { Controller, useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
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
import { Textarea } from '@/components/ui/textarea'
import { FetchModelsDialog } from '../channels/components/dialogs/fetch-models-dialog'
import {
  createChannel,
  fetchAccountModels,
  openAIAccountsKey,
  type LocalAccount,
} from './openai-api'
import {
  channelInput,
  splitModels,
  type AccountChannelInput,
} from './openai-input'

export function OpenAIChannelDialog(props: {
  account: Pick<LocalAccount, 'id' | 'name'>
  models: string[]
  onClose: () => void
}) {
  const { t } = useTranslation()
  const prefix = useId()
  const client = useQueryClient()
  const form = useForm<AccountChannelInput>({
    resolver: zodResolver(channelInput),
    defaultValues: {
      name: props.account.name,
      models: props.models.join(', '),
      concurrency_limit: -1,
      supports_responses_websocket: true,
      use_responses_websocket: false,
      reuse_responses_websocket: true,
    },
  })
  const upstreamWS = useWatch({
    control: form.control,
    name: 'use_responses_websocket',
  })
  const [fetchModelsOpen, setFetchModelsOpen] = useState(false)
  const fetchModels = useCallback(
    () => fetchAccountModels(props.account.id),
    [props.account.id]
  )
  const switches = [
    {
      name: 'supports_responses_websocket',
      label: t('Enable Responses WebSocket'),
      hint: t(
        'Allow this channel to relay GET /v1/responses WebSocket connections'
      ),
    },
    {
      name: 'use_responses_websocket',
      label: t('Use WebSocket for upstream requests'),
      hint: t('openaiAccount.transportHint'),
    },
    {
      name: 'reuse_responses_websocket',
      label: t('channels.wsContinuation.label'),
      hint: t('channels.wsContinuation.description'),
    },
  ] as const
  const save = useMutation({
    mutationFn: (value: AccountChannelInput) =>
      createChannel(props.account.id, value),
    onSuccess: ({ id }) => {
      void client.invalidateQueries({ queryKey: openAIAccountsKey })
      void client.invalidateQueries({ queryKey: ['channels'] })
      toast.success(t('openaiAccount.created', { id }))
      props.onClose()
    },
  })
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) props.onClose()
      }}
    >
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>{t('Create Channel')}</DialogTitle>
          <DialogDescription className='break-words'>
            {t('openaiAccount.channelHint', {
              id: props.account.id,
              name: props.account.name,
            })}
          </DialogDescription>
        </DialogHeader>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit((value) => save.mutate(value))}
        >
          <fieldset disabled={save.isPending} className='space-y-4'>
            <div className='space-y-1'>
              <label htmlFor={prefix + '-name'}>{t('Name *')}</label>
              <Input
                id={prefix + '-name'}
                maxLength={128}
                {...form.register('name')}
              />
            </div>
            <div className='space-y-1'>
              <label htmlFor={prefix + '-models'}>{t('Models *')}</label>
              <Textarea
                id={prefix + '-models'}
                rows={5}
                className='max-h-52 font-mono text-xs'
                {...form.register('models')}
              />
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => setFetchModelsOpen(true)}
              >
                <Download className='mr-2 size-4' />
                {t('Fetch Models')}
              </Button>
              <p className='text-muted-foreground text-xs'>
                {t('openaiAccount.modelsHint')}
              </p>
            </div>
            <div className='space-y-1'>
              <label htmlFor={prefix + '-limit'}>
                {t('openaiAccount.limit')}
              </label>
              <Input
                id={prefix + '-limit'}
                type='number'
                min={-1}
                max={100000000}
                {...form.register('concurrency_limit', { valueAsNumber: true })}
              />
            </div>
            <div className='divide-y rounded-lg border px-3'>
              {switches.map((item) => {
                if (item.name === 'reuse_responses_websocket' && !upstreamWS)
                  return null
                return (
                  <Controller
                    key={item.name}
                    name={item.name}
                    control={form.control}
                    render={({ field }) => (
                      <div className='flex items-center justify-between gap-4 py-3'>
                        <div className='space-y-1'>
                          <label
                            htmlFor={prefix + item.name}
                            className='text-sm font-medium'
                          >
                            {item.label}
                          </label>
                          <p
                            id={prefix + item.name + '-hint'}
                            className='text-muted-foreground text-xs'
                          >
                            {item.hint}
                          </p>
                        </div>
                        <Switch
                          id={prefix + item.name}
                          aria-describedby={prefix + item.name + '-hint'}
                          checked={Boolean(field.value)}
                          onCheckedChange={field.onChange}
                          disabled={save.isPending}
                        />
                      </div>
                    )}
                  />
                )
              })}
            </div>
          </fieldset>
          {Object.keys(form.formState.errors).length > 0 && (
            <p role='alert' className='text-destructive text-sm'>
              {t('upstreamUsage.invalidForm')}
            </p>
          )}
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              disabled={save.isPending}
              onClick={props.onClose}
            >
              {t('Cancel')}
            </Button>
            <Button type='submit' disabled={save.isPending}>
              {save.isPending ? t('Loading...') : t('Create Channel')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
      <FetchModelsDialog
        open={fetchModelsOpen}
        onOpenChange={setFetchModelsOpen}
        customFetcher={fetchModels}
        existingModelsOverride={splitModels(form.watch('models'))}
        onModelsSelected={(models) => {
          form.setValue('models', models.join(', '), { shouldValidate: true })
        }}
        channelName={props.account.name}
      />
    </Dialog>
  )
}
