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
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from '@/components/ui/tooltip'
import { UserAvatar } from '@/components/user-identity'
import { getLogUserName } from '../../lib/utils'
import { useUsageLogsContext } from '../usage-logs-provider'

type LogUser = {
  user_id: number
  qq_id?: string
  display_name?: string
  username?: string
}

export function LogUserCell(props: { log: LogUser }) {
  const { sensitiveVisible, setSelectedUserId, setUserInfoDialogOpen } =
    useUsageLogsContext()
  const name = getLogUserName(props.log)
  if (!name) return null
  const button = (
    <button
      type='button'
      className='flex max-w-full items-center gap-1.5 text-left'
      onClick={(event) => {
        event.stopPropagation()
        setSelectedUserId(props.log.user_id)
        setUserInfoDialogOpen(true)
      }}
    >
      <UserAvatar
        displayName={name}
        qqId={props.log.qq_id}
        masked={!sensitiveVisible}
        className='ring-border/60 size-6 ring-1'
        fallbackClassName='text-[11px]'
      />
      <span className='text-muted-foreground max-w-[100px] truncate text-sm hover:underline'>
        {sensitiveVisible ? name : '••••'}
      </span>
    </button>
  )
  if (!sensitiveVisible || name.length <= 6) return button
  return (
    <Tooltip>
      <TooltipTrigger render={button} delay={300} />
      <TooltipContent side='top'>{name}</TooltipContent>
    </Tooltip>
  )
}
