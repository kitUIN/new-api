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
import { cn } from '@/lib/utils'
import { CopyButton } from '@/components/copy-button'

export function CopyableTextBlock(props: {
  label: string
  value: string
  destructive?: boolean
}) {
  const { t } = useTranslation()
  return (
    <div className='space-y-2'>
      <div className='text-sm font-semibold'>{props.label}</div>
      <div
        className={cn(
          'bg-muted/50 relative rounded-md border p-3',
          props.destructive && 'border-destructive/30'
        )}
      >
        <CopyButton
          className='absolute top-2 right-2'
          tooltip={t('Copy to clipboard')}
          value={props.value}
        />
        <p
          className={cn(
            'pr-10 text-sm leading-relaxed wrap-anywhere whitespace-pre-wrap',
            props.destructive && 'text-destructive'
          )}
        >
          {props.value || '-'}
        </p>
      </div>
    </div>
  )
}
