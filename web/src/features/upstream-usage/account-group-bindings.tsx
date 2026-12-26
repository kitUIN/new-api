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
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

export function AccountGroupBindings(props: {
  groups: string[]
  onBind: () => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  return (
    <div className='flex items-center justify-between gap-2 border-t px-4 py-2'>
      <div className='flex min-w-0 flex-wrap gap-1'>
        {props.groups.map((group) => (
          <Badge
            key={group}
            variant='secondary'
            className='max-w-full font-normal'
          >
            <span className='truncate'>{group}</span>
          </Badge>
        ))}
        {!props.groups.length && (
          <span className='text-muted-foreground text-xs'>
            {t('upstreamUsage.noBinding')}
          </span>
        )}
      </div>
      <Button
        size='sm'
        variant='ghost'
        disabled={props.disabled}
        onClick={props.onBind}
      >
        {t('upstreamUsage.bindGroups')}
      </Button>
    </div>
  )
}
