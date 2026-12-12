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
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { CHANNEL_STATUS } from '@/features/channels/constants'
import { useSystemOptions } from '../hooks/use-system-options'
import type { GroupBoundChannel, GroupChannelOption } from '../types'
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
  options: Map<number, GroupChannelOption>
  invalidName: boolean
  isSaving: boolean
  onDraftChange: (value: GroupChannelDraft[]) => void
  onSave: (channels: ReturnType<typeof groupChannelRows.parse>) => void
}

export function GroupChannelsEditor(props: Props) {
  const { t } = useTranslation()
  const { data: settings } = useSystemOptions()
  const savedRatios = safeJsonParse<Record<string, number>>(
    settings?.data.find((option) => option.key === 'GroupRatio')?.value ?? '{}',
    { fallback: {}, silent: true }
  )
  const isSaved = Object.prototype.hasOwnProperty.call(savedRatios, props.group)
  const disabled =
    props.disabled ||
    props.invalidName ||
    props.isLoading ||
    props.isError ||
    props.isSaving
  const rows = props.draft ?? props.channels.map(groupChannelDraft)
  const selected = new Set(rows.map((row) => row.id))
  const available = Array.from(props.options.values()).filter(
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
      {props.isLoading && (
        <p className='text-muted-foreground text-sm'>{t('Loading...')}</p>
      )}
      {props.isError && (
        <p role='alert' className='text-destructive text-sm'>
          {t('Failed to load channels')}
        </p>
      )}
      {props.disabled && (
        <p className='text-muted-foreground text-sm'>
          {t('Channels can only be assigned to billing groups.')}
        </p>
      )}
      {!props.isLoading && !props.isError && !props.disabled && (
        <>
          <GroupChannelList
            rows={rows}
            options={props.options}
            disabled={disabled}
            errors={errors}
            onChange={props.onDraftChange}
          />
          <p className='text-muted-foreground text-xs leading-relaxed'>
            {t('groupChannels.inherit')}
          </p>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <p className='text-muted-foreground text-xs'>
              {t('groupChannels.saveHint')}
            </p>
            {isSaved && (
              <Button
                type='button'
                size='sm'
                variant='outline'
                disabled={
                  disabled || props.draft === undefined || !parsed.success
                }
                onClick={() => {
                  if (parsed.success) props.onSave(parsed.data)
                }}
              >
                {props.isSaving ? t('Saving...') : t('Save channel selection')}
              </Button>
            )}
          </div>
        </>
      )}
    </div>
  )
}
