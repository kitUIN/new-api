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
import { Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { CHANNEL_STATUS } from '@/features/channels/constants'
import type { GroupChannelOption } from '../types'
import type { GroupChannelDraft } from './group-channel-draft'

const columns =
  'grid-cols-3 items-center gap-2 px-3 py-2 @[30rem]:grid-cols-[minmax(0,1.7fr)_1fr_1fr_1.15fr_2rem]'

type Props = {
  rows: GroupChannelDraft[]
  options: Map<number, GroupChannelOption>
  disabled: boolean
  errors: Set<string>
  onChange: (rows: GroupChannelDraft[]) => void
}

export function GroupChannelList(props: Props) {
  const { t } = useTranslation()
  const errorId = useId()
  const fields = [
    { key: 'priority', label: t('Priority') },
    { key: 'weight', label: t('Weight') },
    { key: 'concurrency_limit', label: t('concurrency.limit') },
  ] as const

  return (
    <div className='@container'>
      <div className='divide-y rounded-lg border'>
        <div
          className={`${columns} bg-muted text-muted-foreground sticky top-0 z-10 hidden rounded-t-lg text-xs font-medium @[30rem]:grid`}
          aria-hidden
        >
          <span>{t('Channel')}</span>
          {fields.map((field) => (
            <span key={field.key}>{field.label}</span>
          ))}
        </div>
        {props.rows.length === 0 && (
          <p className='text-muted-foreground p-4 text-center text-sm'>
            {t('No channels selected')}
          </p>
        )}
        {props.rows.map((row, index) => {
          const channel = props.options.get(row.id)
          const name = channel?.name || t('Unnamed channel')
          const label = `${name} #${row.id}`
          return (
            <div key={row.id} className={`${columns} relative grid`}>
              <div className='col-span-3 min-w-0 pr-9 @[30rem]:col-span-1 @[30rem]:pr-0'>
                <div className='truncate text-sm font-medium' title={label}>
                  {name}
                </div>
                <div className='text-muted-foreground flex flex-wrap items-center gap-1 text-xs'>
                  #{row.id}
                  {channel?.status !== CHANNEL_STATUS.ENABLED && (
                    <Badge variant='secondary'>{t('Disabled')}</Badge>
                  )}
                </div>
              </div>
              {fields.map(({ key, label: fieldLabel }) => {
                const invalid = props.errors.has(`${index}.overrides.${key}`)
                return (
                  <label key={key} className='min-w-0 space-y-1'>
                    <span className='text-muted-foreground block text-xs @[30rem]:sr-only'>
                      {fieldLabel}
                    </span>
                    <Input
                      aria-label={`${label} · ${fieldLabel}`}
                      aria-invalid={invalid}
                      aria-describedby={invalid ? errorId : undefined}
                      inputMode={key === 'priority' ? 'text' : 'numeric'}
                      className='not-placeholder-shown:bg-muted/60 font-medium tabular-nums placeholder:font-normal'
                      placeholder={String(channel?.[key] ?? '')}
                      value={row.overrides[key]}
                      disabled={props.disabled}
                      onChange={(event) => {
                        const next = [...props.rows]
                        next[index] = {
                          ...row,
                          overrides: {
                            ...row.overrides,
                            [key]: event.target.value,
                          },
                        }
                        props.onChange(next)
                      }}
                    />
                  </label>
                )
              })}
              <Button
                type='button'
                variant='ghost'
                size='icon'
                className='text-muted-foreground hover:text-destructive absolute top-2 right-2 @[30rem]:static'
                aria-label={`${t('Remove')} ${label}`}
                disabled={props.disabled}
                onClick={() =>
                  props.onChange(
                    props.rows.filter((item) => item.id !== row.id)
                  )
                }
              >
                <Trash2 />
              </Button>
            </div>
          )
        })}
      </div>
      {props.errors.size > 0 && (
        <p id={errorId} role='alert' className='text-destructive mt-2 text-xs'>
          {t('groupChannels.invalid')}
        </p>
      )}
    </div>
  )
}
