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
  getQQAvatarUrl,
  getUserAvatarFallback,
  getUserAvatarStyle,
} from '@/lib/avatar'
import { cn } from '@/lib/utils'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { formatUserSecondary, getUserDisplayName } from '../lib/stats-user'

export function UserAvatar(props: {
  displayName?: string
  username?: string
  userId?: number
  qqId?: string
  className?: string
}) {
  const avatarName = getUserDisplayName(
    props.displayName,
    props.username,
    props.userId
  )
  const avatarUrl = getQQAvatarUrl(props.qqId)

  return (
    <Avatar className={cn('ring-border/60 size-6 ring-1', props.className)}>
      {avatarUrl && <AvatarImage src={avatarUrl} alt={avatarName} />}
      <AvatarFallback
        className='text-[10px] font-semibold text-white'
        style={getUserAvatarStyle(avatarName)}
      >
        {getUserAvatarFallback(avatarName)}
      </AvatarFallback>
    </Avatar>
  )
}

export function UserIdentity(props: {
  displayName?: string
  username?: string
  userId?: number
  qqId?: string
}) {
  const primary = getUserDisplayName(
    props.displayName,
    props.username,
    props.userId
  )
  const secondary = formatUserSecondary(
    props.displayName,
    props.username,
    props.userId
  )

  return (
    <div className='flex max-w-80 min-w-0 items-center gap-2'>
      <UserAvatar
        displayName={props.displayName}
        username={props.username}
        userId={props.userId}
        qqId={props.qqId}
      />
      <div className='min-w-0'>
        <div className='truncate font-medium'>{primary}</div>
        {secondary && (
          <div className='text-muted-foreground truncate text-xs'>
            {secondary}
          </div>
        )}
      </div>
    </div>
  )
}
