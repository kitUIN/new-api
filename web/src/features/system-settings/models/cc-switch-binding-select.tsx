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
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { emptyCCSwitchProfiles, readCCSwitchProfiles } from '@/lib/cc-switch'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useSystemOptions } from '../hooks/use-system-options'

export function CCSwitchBindingSelect(props: {
  value: string
  onChange: (id: string) => void
}) {
  const { t } = useTranslation()
  const { data } = useSystemOptions()
  const option = data?.data?.find((row) => row.key === 'CCSwitchProfiles')
  const config = readCCSwitchProfiles(option?.value ?? emptyCCSwitchProfiles)
  const fallback = config.profiles.find((p) => p.id === config.default_id)
  const items = [
    {
      value: '',
      label: fallback
        ? t('Use default ({{name}})', { name: fallback.name })
        : t('Use default'),
    },
    ...config.profiles.map((profile) => ({
      value: profile.id,
      label: profile.name + ' · ' + profile.model,
    })),
  ]
  return (
    <div className='space-y-2'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <Label htmlFor='cc-switch-binding'>{t('CC Switch profile')}</Label>
        <Link
          className='text-primary text-xs underline-offset-4 hover:underline'
          to='/system-settings/billing/$section'
          params={{ section: 'cc-switch' }}
        >
          {t('Manage profiles')}
        </Link>
      </div>
      <Select
        value={props.value}
        items={items}
        onValueChange={(value) => {
          if (value !== null) props.onChange(value)
        }}
      >
        <SelectTrigger id='cc-switch-binding' className='w-full'>
          <SelectValue />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          {items.map((item) => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}
