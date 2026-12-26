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
import {
  type LucideIcon,
  Loader2,
  MoreHorizontal,
  Power,
  PowerOff,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from '@/components/ui/tooltip'

type TableActionButtonProps = {
  icon: LucideIcon
  label: string
  tooltip?: string
  onClick: () => void
  loading?: boolean
  disabled?: boolean
  className?: string
  variant?: 'ghost' | 'outline' | 'destructive'
}

export function TableActionButton(props: TableActionButtonProps) {
  const variant = props.variant ?? 'ghost'
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type='button'
            variant={variant}
            size={variant === 'ghost' ? 'icon-sm' : 'icon'}
            className={props.className}
            aria-label={props.label}
            aria-busy={props.loading}
            disabled={props.disabled || props.loading}
            onClick={(event) => {
              event.stopPropagation()
              props.onClick()
            }}
          />
        }
      >
        {props.loading ? (
          <Loader2 className='animate-spin' aria-hidden='true' />
        ) : (
          <props.icon aria-hidden='true' />
        )}
      </TooltipTrigger>
      <TooltipContent>{props.tooltip ?? props.label}</TooltipContent>
    </Tooltip>
  )
}

export function ToggleStatusAction(props: {
  enabled: boolean
  loading: boolean
  onClick: () => void
}) {
  const { t } = useTranslation()
  return (
    <TableActionButton
      label={props.enabled ? t('Disable') : t('Enable')}
      icon={props.enabled ? PowerOff : Power}
      loading={props.loading}
      className={
        props.enabled
          ? 'text-destructive hover:text-destructive'
          : 'text-success hover:text-success'
      }
      onClick={props.onClick}
    />
  )
}

export function RowMenuTrigger() {
  const { t } = useTranslation()
  return (
    <DropdownMenuTrigger
      render={
        <Button
          type='button'
          variant='ghost'
          size='icon'
          aria-label={t('Open menu')}
          className='data-popup-open:bg-muted'
        />
      }
    >
      <MoreHorizontal aria-hidden='true' />
    </DropdownMenuTrigger>
  )
}
