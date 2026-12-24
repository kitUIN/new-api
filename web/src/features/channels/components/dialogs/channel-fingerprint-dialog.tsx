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
import { useMemo } from 'react'
import { z } from 'zod'
import dayjs from 'dayjs'
import { Controller, useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Fingerprint, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from '@/components/ui/combobox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  getChannel,
  testChannelFingerprint,
  updateChannelFingerprintSchedule,
} from '../../api'
import {
  channelsQueryKeys,
  extractMappingSourceModels,
  extractRedirectModels,
  isChannelEnabled,
  parseModelsList,
} from '../../lib'
import type { Channel } from '../../types'
import { FingerprintResults } from './fingerprint-results'

const schema = z.object({
  model: z.string(),
  enabled: z.boolean(),
  minutes: z.number().int().min(1).max(10080),
  stream: z.boolean(),
})

function running(channel?: Channel) {
  return (channel?.fingerprint?.running_until ?? 0) > dayjs().unix()
}

type Props = { channel: Channel; onClose: () => void }

export function ChannelFingerprintDialog(props: Props) {
  const { t } = useTranslation()
  const id = props.channel.id
  const detail = useQuery({
    queryKey: channelsQueryKeys.detail(id),
    queryFn: () => getChannel(id),
    refetchOnMount: 'always',
    refetchInterval: (query) =>
      running(query.state.data?.data) ? 2500 : 30000,
  })
  const channel = detail.data?.data

  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className='max-h-[90dvh] overflow-y-auto sm:max-w-lg'>
        <DialogHeader className='pr-6'>
          <DialogTitle className='flex min-w-0 items-center gap-2'>
            <Fingerprint className='size-5 shrink-0' />
            {t('channels.fingerprint.title')}
            <span className='text-muted-foreground truncate text-sm font-normal'>
              {props.channel.name}
            </span>
          </DialogTitle>
          <DialogDescription>
            {t('channels.fingerprint.hint')}
          </DialogDescription>
        </DialogHeader>
        {detail.isLoading && (
          <Loader2 className='mx-auto size-5 animate-spin' />
        )}
        {channel && (
          <FingerprintForm
            key={JSON.stringify([
              channel.fingerprint?.model,
              channel.fingerprint?.interval_minutes,
              channel.fingerprint?.stream,
            ])}
            channel={channel}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function FingerprintForm({ channel }: { channel: Channel }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const state = channel.fingerprint
  const models = useMemo(() => {
    const mapping = channel.model_mapping ?? ''
    const sources = new Set(extractMappingSourceModels(mapping))
    const targets = extractRedirectModels(mapping).filter(
      (model) => !sources.has(model)
    )
    return Array.from(
      new Set([...parseModelsList(channel.models), ...targets])
    ).filter((name) => !name.endsWith('-openai-compact'))
  }, [channel.models, channel.model_mapping])
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      model:
        state?.model ||
        models.find((name) => name === channel.test_model) ||
        models[0] ||
        '',
      enabled: !!state?.interval_minutes,
      minutes: state?.interval_minutes || 60,
      stream: state?.stream !== false,
    },
  })
  const [name, enabled] = useWatch({
    control: form.control,
    name: ['model', 'enabled'],
  })
  const refresh = () =>
    client.invalidateQueries({ queryKey: channelsQueryKeys.detail(channel.id) })
  const test = useMutation({
    mutationFn: () =>
      testChannelFingerprint(channel.id, name, form.getValues('stream')),
    onSettled: refresh,
  })
  const save = useMutation({
    mutationFn: (data: z.infer<typeof schema>) =>
      updateChannelFingerprintSchedule(
        channel.id,
        data.model,
        data.enabled ? data.minutes : 0,
        data.stream
      ),
    onSuccess: (res) => {
      if (res.success) toast.success(t('Saved successfully'))
    },
    onSettled: refresh,
  })
  const busy = test.isPending || running(channel)
  const valid = models.includes(name)
  return (
    <>
      <div className='grid min-w-0 gap-2'>
        <Label htmlFor='fingerprint-model'>{t('Model')}</Label>
        <div className='grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2'>
          <Controller
            control={form.control}
            name='model'
            render={({ field }) => (
              <Combobox
                items={models}
                value={field.value || null}
                onValueChange={(value) => field.onChange(value ?? '')}
              >
                <ComboboxInput
                  id='fingerprint-model'
                  placeholder={t('Model')}
                />
                <ComboboxContent>
                  <ComboboxEmpty>{t('No models found')}</ComboboxEmpty>
                  <ComboboxList>
                    {(item: string) => (
                      <ComboboxItem key={item} value={item}>
                        <span className='truncate'>{item}</span>
                      </ComboboxItem>
                    )}
                  </ComboboxList>
                </ComboboxContent>
              </Combobox>
            )}
          />
          <Button
            disabled={!isChannelEnabled(channel) || busy || !valid}
            onClick={() => test.mutate()}
          >
            {busy && <Loader2 className='size-4 animate-spin' />}
            {busy ? t('Testing...') : t('channels.fingerprint.run')}
          </Button>
        </div>
        {!isChannelEnabled(channel) && (
          <p className='text-muted-foreground text-xs'>
            {t('channels.fingerprint.paused')}
          </p>
        )}
        {!valid && (
          <p className='text-destructive text-xs'>
            {t('channels.fingerprint.invalidModel')}
          </p>
        )}
      </div>
      <form
        className='grid min-w-0 gap-3 rounded-lg border p-3'
        onSubmit={form.handleSubmit((data) => save.mutate(data))}
      >
        <div className='flex items-center justify-between gap-3 rounded-lg border p-3'>
          <div className='space-y-0.5'>
            <Label htmlFor='fingerprint-stream'>
              {t('channels.fingerprint.stream')}
            </Label>
            <p className='text-muted-foreground text-xs'>
              {t('channels.fingerprint.streamHint')}
            </p>
          </div>
          <Controller
            control={form.control}
            name='stream'
            render={({ field }) => (
              <Switch
                id='fingerprint-stream'
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />
        </div>
        <div className='flex items-center justify-between'>
          <Label htmlFor='fingerprint-enabled'>
            {t('channels.fingerprint.schedule')}
          </Label>
          <Controller
            control={form.control}
            name='enabled'
            render={({ field }) => (
              <Switch
                id='fingerprint-enabled'
                checked={field.value}
                onCheckedChange={(checked) => {
                  field.onChange(checked)
                  if (!checked) form.resetField('minutes')
                }}
              />
            )}
          />
        </div>
        {enabled && (
          <div className='flex items-center justify-between gap-2'>
            <Label htmlFor='fingerprint-minutes'>
              {t('channels.fingerprint.interval')}
            </Label>
            <Input
              id='fingerprint-minutes'
              type='number'
              min={1}
              max={10080}
              required
              className='w-24'
              {...form.register('minutes', { valueAsNumber: true })}
            />
          </div>
        )}
        <div className='flex items-center justify-between gap-2'>
          <span className='text-muted-foreground text-xs wrap-anywhere'>
            {state?.next_run_at && isChannelEnabled(channel)
              ? t('channels.fingerprint.next', {
                  model: state.model,
                  time: dayjs.unix(state.next_run_at).format('MM-DD HH:mm'),
                })
              : t('Disabled')}
          </span>
          <Button
            type='submit'
            variant='outline'
            size='sm'
            disabled={save.isPending || (enabled && !valid)}
          >
            {save.isPending && <Loader2 className='size-4 animate-spin' />}
            {t('channels.fingerprint.save')}
          </Button>
        </div>
      </form>
      <FingerprintResults state={state} />
    </>
  )
}
