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
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

interface TemporaryQuotaFieldsProps {
  description: string
  days: string
  onDescriptionChange: (value: string) => void
  onDaysChange: (value: string) => void
  disabled?: boolean
}

export function TemporaryQuotaFields(props: TemporaryQuotaFieldsProps) {
  const { t } = useTranslation()
  const id = useId()
  const unlimited = props.days === '0'
  return (
    <>
      <div className='min-w-0 space-y-2'>
        <Label htmlFor={`${id}-description`}>
          {t('temporary.description')}
        </Label>
        <Input
          id={`${id}-description`}
          maxLength={120}
          required
          disabled={props.disabled}
          value={props.description}
          onChange={(event) => props.onDescriptionChange(event.target.value)}
        />
      </div>
      <div className='min-w-0 space-y-2'>
        <Label htmlFor={`${id}-days`}>{t('temporary.validity')}</Label>
        <div className='flex min-h-9 flex-wrap items-center gap-3'>
          <Label className='gap-2'>
            <Switch
              id={`${id}-unlimited`}
              aria-label={t('temporary.unlimited')}
              disabled={props.disabled}
              checked={unlimited}
              onCheckedChange={(checked) =>
                props.onDaysChange(checked ? '0' : '7')
              }
            />
            {t('temporary.unlimited')}
          </Label>
          {!unlimited && (
            <Input
              id={`${id}-days`}
              className='w-24'
              type='number'
              min={1}
              max={36500}
              step={1}
              required
              disabled={props.disabled}
              value={props.days}
              onChange={(event) =>
                props.onDaysChange(
                  event.target.value === '0' ? '' : event.target.value
                )
              }
            />
          )}
        </div>
      </div>
    </>
  )
}
