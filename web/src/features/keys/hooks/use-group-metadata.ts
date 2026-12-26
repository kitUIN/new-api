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
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { TimedRatioSnapshot } from '@/lib/api'
import { userGroupsQueryOptions } from '@/lib/group-queries'
import { getRuleAutoGroupLabel } from '@/lib/rule-auto-groups'

export type ApiKeyGroupDisplayInfo = {
  label: string
  ratio?: number | string
  timedRatio?: TimedRatioSnapshot
  isAutoGroup?: boolean
}

export function useGroupMetadata(): Record<string, ApiKeyGroupDisplayInfo> {
  const { t } = useTranslation()
  const { data } = useQuery({
    ...userGroupsQueryOptions(),
    select: (res) => {
      if (!res.success || !res.data) return {}
      const metadata: Record<string, ApiKeyGroupDisplayInfo> = {}
      for (const [group, info] of Object.entries(res.data)) {
        metadata[group] = {
          label: info.is_auto_group
            ? getRuleAutoGroupLabel(group, info.label || group, t)
            : info.label || group,
          ratio: info.ratio,
          timedRatio: info.timed_ratio,
          isAutoGroup: info.is_auto_group,
        }
      }
      return metadata
    },
  })

  return data ?? {}
}
