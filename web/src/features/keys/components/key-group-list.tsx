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
import { cn } from '@/lib/utils'
import { GroupBadge } from '@/components/group-badge'
import { StatusBadge } from '@/components/status-badge'
import type { ApiKeyGroupDisplayInfo } from '../hooks/use-group-metadata'

export function KeyGroupList({
  groups,
  currentLevel,
  metadata,
  compact = false,
}: {
  groups: string[]
  currentLevel?: number
  metadata: Record<string, ApiKeyGroupDisplayInfo>
  compact?: boolean
}) {
  const displayedGroups = groups.slice(0, 3)

  return (
    <span
      className={cn(
        'flex flex-wrap items-center gap-1.5 text-xs whitespace-normal',
        compact ? 'min-w-max' : 'min-w-[18rem]'
      )}
    >
      {displayedGroups.map((group, index) => (
        <span
          key={`${group}-${index}`}
          className='inline-flex min-w-max items-center gap-1'
        >
          <StatusBadge
            label={`P${index}`}
            variant={index === currentLevel ? 'success' : 'info'}
            copyable={false}
            className='shrink-0'
          />
          <GroupBadge
            group={group}
            ratio={metadata[group]?.ratio}
            timedRatio={metadata[group]?.timedRatio}
          />
        </span>
      ))}
      {groups.length > 3 && (
        <StatusBadge
          label={`+${groups.length - 3}`}
          variant='neutral'
          copyable={false}
          className='shrink-0'
        />
      )}
    </span>
  )
}
