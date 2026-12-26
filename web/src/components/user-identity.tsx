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
import { formatUserSecondary, getUserDisplayName } from '@/lib/user-identity'
import { cn } from '@/lib/utils'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'

type UserIdentityProps = {
  displayName?: string
  username?: string
  userId?: number
  qqId?: string
  className?: string
}

type UserAvatarProps = UserIdentityProps & {
  src?: string
  fallbackClassName?: string
  masked?: boolean
}

export function UserAvatar(props: UserAvatarProps) {
  const name = getUserDisplayName(
    props.displayName,
    props.username,
    props.userId
  )
  const image = props.masked
    ? undefined
    : props.src || getQQAvatarUrl(props.qqId)
  return (
    <Avatar className={cn('size-7 shrink-0', props.className)}>
      {image && <AvatarImage src={image} alt={name} />}
      <AvatarFallback
        className={cn('text-xs font-semibold', props.fallbackClassName)}
        style={props.masked ? undefined : getUserAvatarStyle(name)}
      >
        {props.masked ? '•' : getUserAvatarFallback(name)}
      </AvatarFallback>
    </Avatar>
  )
}

export function UserIdentity(props: UserIdentityProps) {
  const name = getUserDisplayName(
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
    <span
      className={cn(
        'flex max-w-80 min-w-0 items-center gap-2 text-left',
        props.className
      )}
    >
      <UserAvatar displayName={name} qqId={props.qqId} />
      <span className='min-w-0'>
        <span className='block truncate text-sm font-medium' title={name}>
          {name}
        </span>
        {secondary && (
          <span
            className='text-muted-foreground block truncate text-xs'
            title={secondary}
          >
            {secondary}
          </span>
        )}
      </span>
    </span>
  )
}
