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
import { z } from 'zod'
import { useController, useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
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
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { getLogUserName } from '../../lib/utils'
import {
  getSessionChannelOptions,
  sessionSelection,
  updateSessionChannels,
  type RelaySession,
} from '../../session-api'

interface Props {
  sessions: RelaySession[]
  onClose: () => void
  onSaved: () => void
}

const schema = z.object({ group: z.string(), channel: z.string().min(1) })

export function SessionChannelDialog(props: Props) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const count = props.sessions.length
  const selection = sessionSelection(props.sessions)
  const options = useQuery({
    queryKey: ['relay-session-channels', selection],
    queryFn: () => getSessionChannelOptions(selection),
    retry: false,
  })
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: { group: '', channel: '' },
  })
  const group = useController({ name: 'group', control: form.control }).field
  const channel = useController({
    name: 'channel',
    control: form.control,
  }).field
  const mutation = useMutation({
    mutationFn: (values: z.infer<typeof schema>) =>
      updateSessionChannels(
        props.sessions,
        values.group,
        Number(values.channel)
      ),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['relay-sessions'] })
      toast.success(t('usageLogs.sessions.channelUpdated', { count }))
      props.onSaved()
    },
  })
  // Use nonempty UI values. The API's empty group means "keep each group".
  const groups = (options.data ?? [])
    .filter(
      (item) =>
        !item.group ||
        !options.data?.some((option) => !option.group) ||
        !props.sessions.every((s) => s.last_group === item.group)
    )
    .map((item) => ({
      label: item.group || t('usageLogs.sessions.keepGroups'),
      value: `group:${item.group}`,
    }))
  const groupValue = `group:${group.value}`
  const channels = (
    options.data?.find((item) => item.group === group.value)?.channels ?? []
  ).map((item) => ({
    label: `#${item.id} · ${item.name}`,
    value: String(item.id),
  }))
  const canSave =
    channels.some((item) => item.value === channel.value) &&
    props.sessions.some(
      (s) =>
        s.channel_id !== Number(channel.value) ||
        (group.value && group.value !== s.last_group)
    )
  const error = options.error || mutation.error
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) props.onClose()
      }}
    >
      <DialogContent className='max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>
            {count === 1
              ? t('usageLogs.sessions.changeChannel')
              : t('usageLogs.sessions.batchChannel', { count })}
          </DialogTitle>
          <DialogDescription>
            {t('usageLogs.sessions.lockHint')}
          </DialogDescription>
        </DialogHeader>
        <div className='bg-muted/50 max-h-36 space-y-1.5 overflow-y-auto rounded-md px-3 py-2 text-xs'>
          {props.sessions.map((s) => (
            <div key={s.id} className='flex items-center justify-between gap-3'>
              <div className='min-w-0'>
                <div className='truncate'>
                  {getLogUserName(s)} · {s.model_name}
                </div>
                <div
                  className='text-muted-foreground truncate font-mono'
                  title={s.session_key}
                >
                  {s.session_key}
                </div>
              </div>
              <span className='max-w-[45%] truncate' title={s.channel_name}>
                {s.last_group} · #{s.channel_id} {s.channel_name}
              </span>
            </div>
          ))}
        </div>
        {options.isPending && <Spinner />}
        {error && (
          <p role='alert' className='text-destructive text-sm'>
            {error.message || t('usageLogs.sessions.loadFailed')}
          </p>
        )}
        {options.data?.length === 0 && (
          <p role='status' className='text-muted-foreground text-sm'>
            {t('usageLogs.sessions.noChannels')}
          </p>
        )}
        <form
          id='session-channel-form'
          onSubmit={form.handleSubmit((values) => {
            if (canSave && !mutation.isPending && !options.isError)
              mutation.mutate(values)
          })}
        >
          {groups.length > 0 && (
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor='route-group'>{t('Group')}</FieldLabel>
                <Select
                  items={groups}
                  value={
                    groups.some((item) => item.value === groupValue)
                      ? groupValue
                      : null
                  }
                  onValueChange={(value) => {
                    if (value === null) return
                    group.onChange(value.slice('group:'.length))
                    channel.onChange('')
                  }}
                  disabled={mutation.isPending}
                >
                  <SelectTrigger id='route-group' className='w-full'>
                    <SelectValue placeholder={t('Select a group')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      {groups.map((item) => (
                        <SelectItem key={item.value} value={item.value}>
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </Field>
              <Field>
                <FieldLabel htmlFor='route-channel'>{t('Channel')}</FieldLabel>
                <Select
                  items={channels}
                  value={channel.value || null}
                  onValueChange={(value) => channel.onChange(value ?? '')}
                  disabled={!channels.length || mutation.isPending}
                >
                  <SelectTrigger id='route-channel' className='w-full'>
                    <SelectValue
                      placeholder={t('usageLogs.sessions.selectChannel')}
                    />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      {channels.map((item) => (
                        <SelectItem key={item.value} value={item.value}>
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </Field>
            </FieldGroup>
          )}
        </form>
        <DialogFooter>
          <Button
            variant='outline'
            disabled={mutation.isPending}
            onClick={props.onClose}
          >
            {t('Cancel')}
          </Button>
          <Button
            type='submit'
            form='session-channel-form'
            disabled={!canSave || options.isError || mutation.isPending}
          >
            {mutation.isPending && <Spinner data-icon='inline-start' />}
            {t('Confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
