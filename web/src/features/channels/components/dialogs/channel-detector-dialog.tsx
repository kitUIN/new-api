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
import { AlertTriangle, Brain, Fingerprint, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription } from '@/components/ui/alert'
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
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  getChannel,
  runChannelDetector,
  updateChannelDetectorSchedule,
} from '../../api'
import {
  channelsQueryKeys,
  extractMappingSourceModels,
  extractRedirectModels,
  isChannelEnabled,
  parseModelsList,
} from '../../lib'
import type { Channel, ChannelDetector } from '../../types'
import { DetectorHistory } from './detector-history'

const schema = z.object({
  model: z.string(),
  enabled: z.boolean(),
  minutes: z.number().int().min(1).max(10080),
  stream: z.boolean(),
})

const INTERVAL_PRESETS = [
  { minutes: 15, unit: 'm' as const, count: 15 },
  { minutes: 30, unit: 'm' as const, count: 30 },
  { minutes: 60, unit: 'h' as const, count: 1 },
  { minutes: 360, unit: 'h' as const, count: 6 },
  { minutes: 1440, unit: 'h' as const, count: 24 },
]

function running(kind: ChannelDetector, channel?: Channel) {
  return (channel?.[kind]?.running_until ?? 0) > dayjs().unix()
}

type Props = { kind: ChannelDetector; channel: Channel; onClose: () => void }

export function ChannelDetectorDialog(props: Props) {
  const { t } = useTranslation()
  const id = props.channel.id
  const degradation = props.kind === 'degradation'
  const Icon = degradation ? Brain : Fingerprint
  const detail = useQuery({
    queryKey: [...channelsQueryKeys.detail(id), props.kind],
    queryFn: () => getChannel(id, props.kind),
    refetchOnMount: 'always',
    refetchInterval: (query) =>
      running(props.kind, query.state.data?.data) ? 2500 : 30000,
  })
  const channel = detail.data?.data
  const state = channel?.[props.kind]

  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className='max-h-[90dvh] grid-cols-[minmax(0,1fr)] grid-rows-[auto_minmax(0,1fr)_auto] overflow-hidden sm:max-w-xl lg:max-w-[980px]'>
        <DialogHeader className='pr-6'>
          <DialogTitle className='flex min-w-0 items-center gap-2'>
            <Icon className='size-4 shrink-0' />
            <span>
              {degradation
                ? t('channels.degradation.title')
                : t('channels.fingerprint.title')}
            </span>
            <span className='text-muted-foreground truncate text-sm font-normal'>
              {props.channel.name}
            </span>
          </DialogTitle>
          <DialogDescription className='text-xs leading-relaxed'>
            {degradation
              ? t('channels.degradation.hint')
              : t('channels.fingerprint.hint')}
          </DialogDescription>
        </DialogHeader>

        <div className='space-y-4 overflow-y-auto py-1 pr-1'>
          {detail.isLoading && (
            <div className='flex items-center justify-center py-8'>
              <Loader2 className='text-muted-foreground size-5 animate-spin' />
            </div>
          )}
          {channel && (
            <DetectorForm
              kind={props.kind}
              key={JSON.stringify([
                props.kind,
                state?.model,
                state?.interval_minutes,
                state?.stream,
              ])}
              channel={channel}
            />
          )}
        </div>

        <DialogFooter>
          <Button variant='outline' onClick={props.onClose}>
            {t('Close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function DetectorForm(props: Pick<Props, 'channel' | 'kind'>) {
  const channel = props.channel
  const { t } = useTranslation()
  const client = useQueryClient()
  const state = channel[props.kind]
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

  const [name, enabled, minutes] = useWatch({
    control: form.control,
    name: ['model', 'enabled', 'minutes'],
  })
  const { isDirty } = form.formState

  const refresh = () =>
    client.invalidateQueries({ queryKey: channelsQueryKeys.detail(channel.id) })

  const test = useMutation({
    mutationFn: () =>
      runChannelDetector(
        channel.id,
        props.kind,
        name,
        form.getValues('stream')
      ),
    onSuccess: (res) => {
      if (res.success) toast.success(t('channels.detector.started'))
    },
    onSettled: refresh,
  })

  const save = useMutation({
    mutationFn: (data: z.infer<typeof schema>) =>
      updateChannelDetectorSchedule(
        channel.id,
        props.kind,
        data.model,
        data.enabled ? data.minutes : 0,
        data.stream
      ),
    onSuccess: (res) => {
      if (res.success) toast.success(t('Saved successfully'))
    },
    onSettled: refresh,
  })

  const channelEnabled = isChannelEnabled(channel)
  const isRunning = running(props.kind, channel)
  const busy = test.isPending || isRunning
  const valid = models.includes(name)
  const hasSchedule = Boolean(state?.next_run_at && state.interval_minutes > 0)

  return (
    <>
      {!channelEnabled && (
        <Alert className='bg-muted/40 border-border'>
          <AlertTriangle className='text-warning size-4' />
          <AlertDescription className='text-xs'>
            {t('channels.fingerprint.paused')}
          </AlertDescription>
        </Alert>
      )}

      {isRunning && (
        <Alert className='bg-muted/40 border-border'>
          <Loader2 className='text-muted-foreground size-4 animate-spin' />
          <AlertDescription className='text-xs'>
            {t('channels.detector.running')}
          </AlertDescription>
        </Alert>
      )}

      <div className='grid items-start gap-4 lg:grid-cols-[minmax(0,4fr)_minmax(0,5fr)] lg:grid-rows-[auto_1fr] lg:gap-x-5'>
        <div className='min-w-0 space-y-2'>
          <Label htmlFor='detector-model'>{t('Model')}</Label>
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
                    id='detector-model'
                    placeholder={t('Model')}
                    className='w-full'
                  />
                  <ComboboxContent>
                    <ComboboxEmpty>{t('No models found')}</ComboboxEmpty>
                    <ComboboxList>
                      {(item: string) => (
                        <ComboboxItem key={item} value={item}>
                          <span className='truncate font-mono text-xs'>
                            {item}
                          </span>
                        </ComboboxItem>
                      )}
                    </ComboboxList>
                  </ComboboxContent>
                </Combobox>
              )}
            />
            <Button
              className='px-4'
              disabled={!channelEnabled || busy || !valid}
              onClick={() => test.mutate()}
            >
              {busy && <Loader2 className='size-4 animate-spin' />}
              {busy ? t('Testing...') : t('channels.fingerprint.run')}
            </Button>
          </div>
          {!valid && (
            <p className='text-destructive text-xs'>
              {t('channels.fingerprint.invalidModel')}
            </p>
          )}
        </div>

        <DetectorHistory state={state} key={test.submittedAt} />

        <form
          className='divide-border min-w-0 divide-y overflow-hidden rounded-lg border'
          onSubmit={form.handleSubmit((data) => save.mutate(data))}
        >
          <div className='flex items-center justify-between gap-4 px-4 py-3'>
            <div className='min-w-0 space-y-0.5'>
              <Label htmlFor='detector-stream' className='cursor-pointer'>
                {t('channels.fingerprint.stream')}
              </Label>
              <p className='text-muted-foreground text-xs'>
                {t('channels.detector.streamHint')}
              </p>
            </div>
            <Controller
              control={form.control}
              name='stream'
              render={({ field }) => (
                <Switch
                  id='detector-stream'
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              )}
            />
          </div>

          <div className='flex items-center justify-between gap-4 px-4 py-3'>
            <div className='min-w-0 space-y-0.5'>
              <Label htmlFor='detector-enabled' className='cursor-pointer'>
                {t('channels.fingerprint.schedule')}
              </Label>
              <p className='text-muted-foreground text-xs'>
                {enabled ? t('channels.detector.offset') : t('Disabled')}
              </p>
            </div>
            <Controller
              control={form.control}
              name='enabled'
              render={({ field }) => (
                <Switch
                  id='detector-enabled'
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
            <div className='bg-muted/20 space-y-2.5 px-4 py-3'>
              <div className='flex items-center justify-between gap-3'>
                <Label htmlFor='detector-minutes' className='text-sm'>
                  {t('channels.fingerprint.interval')}
                </Label>
                <Input
                  id='detector-minutes'
                  type='number'
                  min={1}
                  max={10080}
                  required
                  className='w-24 text-right tabular-nums'
                  {...form.register('minutes', { valueAsNumber: true })}
                />
              </div>
              <div className='flex flex-wrap items-center gap-1.5'>
                {INTERVAL_PRESETS.map((preset) => {
                  const active = minutes === preset.minutes
                  const label =
                    preset.unit === 'm'
                      ? t('channels.detector.minutesShort', {
                          count: preset.count,
                        })
                      : t('channels.detector.hoursShort', {
                          count: preset.count,
                        })
                  return (
                    <Button
                      key={preset.minutes}
                      type='button'
                      size='xs'
                      variant={active ? 'secondary' : 'outline'}
                      className={cn(
                        'tabular-nums',
                        active && 'border-foreground/20 font-medium'
                      )}
                      onClick={() =>
                        form.setValue('minutes', preset.minutes, {
                          shouldDirty: true,
                          shouldValidate: true,
                        })
                      }
                    >
                      {label}
                    </Button>
                  )
                })}
              </div>
            </div>
          )}

          <div className='bg-muted/35 flex flex-wrap items-center justify-between gap-3 px-4 py-2.5'>
            <span className='text-muted-foreground flex min-w-0 items-center gap-2 text-xs tabular-nums'>
              <span
                className={cn(
                  'size-1.5 shrink-0 rounded-full',
                  hasSchedule && channelEnabled
                    ? 'bg-success'
                    : hasSchedule
                      ? 'bg-warning'
                      : 'bg-muted-foreground/40'
                )}
              />
              <span className='truncate'>
                {hasSchedule && channelEnabled && state?.next_run_at
                  ? t('channels.fingerprint.next', {
                      model: state.model,
                      time: dayjs.unix(state.next_run_at).format('MM-DD HH:mm'),
                    })
                  : isDirty
                    ? t('channels.detector.unsaved')
                    : t('Disabled')}
              </span>
            </span>
            <Button
              type='submit'
              variant={isDirty ? 'default' : 'outline'}
              size='sm'
              disabled={save.isPending || (enabled && !valid)}
            >
              {save.isPending && <Loader2 className='size-3.5 animate-spin' />}
              {t('channels.fingerprint.save')}
            </Button>
          </div>
        </form>
      </div>
    </>
  )
}
