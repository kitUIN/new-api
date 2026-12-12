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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { CHANNEL_STATUS } from '@/features/channels/constants'
import { getGroupChannelOptions, setGroupChannels } from '../api'
import { useSystemOptions } from '../hooks/use-system-options'
import type { GroupBoundChannel } from '../types'
import { safeJsonParse } from '../utils/json-parser'
import { AddGroupChannelDialog } from './add-group-channel-dialog'
import {
  groupChannelDraft,
  groupChannelRows,
  type GroupChannelDraft,
} from './group-channel-draft'
import { GroupChannelList } from './group-channel-list'

type Props = {
  group: string
  channels: GroupBoundChannel[]
  isLoading: boolean
  isError: boolean
  disabled: boolean
  draft?: GroupChannelDraft[]
  onDraftChange: (value: GroupChannelDraft[] | undefined) => void
}

export function GroupChannelsEditor(props: Props) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const optionsQuery = useQuery({
    queryKey: ['group-channel-options'],
    queryFn: getGroupChannelOptions,
  })
  const options = useMemo(
    () => new Map(optionsQuery.data?.map((channel) => [channel.id, channel])),
    [optionsQuery.data]
  )
  const { data: settings } = useSystemOptions()
  const savedRatios = safeJsonParse<Record<string, number>>(
    settings?.data.find((option) => option.key === 'GroupRatio')?.value ?? '{}',
    { fallback: {}, silent: true }
  )
  const isSaved = Object.prototype.hasOwnProperty.call(savedRatios, props.group)
  const mutation = useMutation({
    mutationFn: (channels: Parameters<typeof setGroupChannels>[1]) =>
      setGroupChannels(props.group, channels),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['channel-group-bindings'] }),
        queryClient.invalidateQueries({ queryKey: ['channels'] }),
        queryClient.invalidateQueries({ queryKey: ['pricing'] }),
        queryClient.invalidateQueries({ queryKey: ['groups'] }),
      ])
      props.onDraftChange(undefined)
      toast.success(t('Channel selection saved'))
    },
    onError: () => toast.error(t('Failed to save channel selection')),
  })
  const loading = props.isLoading || optionsQuery.isPending
  const failed = props.isError || optionsQuery.isError
  const disabled =
    props.disabled || !isSaved || loading || failed || mutation.isPending
  const rows = props.draft ?? props.channels.map(groupChannelDraft)
  const selected = new Set(rows.map((row) => row.id))
  const available = (optionsQuery.data ?? []).filter(
    (channel) =>
      channel.status === CHANNEL_STATUS.ENABLED && !selected.has(channel.id)
  )
  const parsed = groupChannelRows.safeParse(rows)
  const errors = new Set(
    parsed.error?.issues.map((issue) => issue.path.map(String).join('.'))
  )

  return (
    <div className='space-y-2'>
      <div className='flex items-center justify-between gap-2'>
        <Label>
          {t('Channels')} · {rows.length}
        </Label>
        <AddGroupChannelDialog
          disabled={disabled}
          available={available}
          onAdd={(channel) =>
            props.onDraftChange([...rows, groupChannelDraft(channel)])
          }
        />
      </div>
      {loading && (
        <p className='text-muted-foreground text-sm'>{t('Loading...')}</p>
      )}
      {failed && (
        <p role='alert' className='text-destructive text-sm'>
          {t('Failed to load channels')}
        </p>
      )}
      {props.disabled && (
        <p className='text-muted-foreground text-sm'>
          {t('Channels can only be assigned to billing groups.')}
        </p>
      )}
      {!isSaved && (
        <p className='text-muted-foreground text-sm'>
          {t('Save the group before assigning channels.')}
        </p>
      )}
      {!loading && !failed && !props.disabled && (
        <>
          <GroupChannelList
            rows={rows}
            options={options}
            disabled={disabled}
            errors={errors}
            onChange={props.onDraftChange}
          />
          <p className='text-muted-foreground text-xs leading-relaxed'>
            {t('groupChannels.inherit')}
          </p>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Save channel selection separately. Other group memberships are preserved.'
              )}
            </p>
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={
                disabled || props.draft === undefined || !parsed.success
              }
              onClick={() => {
                if (parsed.success) mutation.mutate(parsed.data)
              }}
            >
              {mutation.isPending
                ? t('Saving...')
                : t('Save channel selection')}
            </Button>
          </div>
        </>
      )}
    </div>
  )
}
