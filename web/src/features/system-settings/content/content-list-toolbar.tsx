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
import { Plus, Save, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { SettingsSwitchField } from '../components/settings-form-layout'

export function ContentListToolbar(props: {
  addLabel: string
  selectedCount: number
  saving: boolean
  hasChanges: boolean
  enabled: boolean
  onEnabledChange: (value: boolean) => void
  onAdd: () => void
  onDelete: () => void
  onSave: () => void
}) {
  const { t } = useTranslation()
  return (
    <div className='flex flex-wrap items-center justify-between gap-2'>
      <div className='flex flex-wrap items-center gap-2'>
        <Button disabled={props.saving} onClick={props.onAdd} size='sm'>
          <Plus className='mr-2 h-4 w-4' />
          {props.addLabel}
        </Button>
        <Button
          onClick={props.onDelete}
          size='sm'
          variant='destructive'
          disabled={props.selectedCount === 0 || props.saving}
        >
          <Trash2 className='mr-2 h-4 w-4' />
          {t('Delete (')}
          {props.selectedCount})
        </Button>
        <Button
          onClick={props.onSave}
          size='sm'
          variant='secondary'
          disabled={!props.hasChanges || props.saving}
        >
          <Save className='mr-2 h-4 w-4' />
          {props.saving ? t('Saving...') : t('Save Settings')}
        </Button>
      </div>
      <SettingsSwitchField
        checked={props.enabled}
        disabled={props.saving}
        onCheckedChange={props.onEnabledChange}
        label={t('Enabled')}
        className='border-b-0 py-0'
      />
    </div>
  )
}
