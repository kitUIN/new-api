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
import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { userGroupsQueryOptions } from '@/lib/group-queries'
import { getRuleAutoGroupLabel } from '@/lib/rule-auto-groups'
import { getPerfGroupHealth } from '@/features/performance-metrics/api'
import type { PerfGroupHealth } from '@/features/performance-metrics/types'
import { getGroupUpstreamUsage } from '@/features/upstream-usage/api'
import type { ApiKeyGroupOption } from '../components/api-key-group-combobox'

const GROUP_HEALTH_WINDOW_HOURS = 24
const GROUP_HEALTH_INTERVAL_MINUTES = 10

type GroupSourceEntry = [
  string,
  {
    label?: string
    desc: string
    ratio: ApiKeyGroupOption['ratio']
    timed_ratio?: ApiKeyGroupOption['timedRatio']
    is_auto_group?: boolean
    is_combination_group?: boolean
    combination_members?: ApiKeyGroupOption['combinationMembers']
    auto_group_type?: string
    models?: string[]
  },
]

function calculateRecentAvailability(group?: PerfGroupHealth) {
  const lastBucket = group?.buckets.at(-1)
  if (lastBucket?.request_count && lastBucket.request_count > 0) {
    return {
      recentAvailability: lastBucket.success_rate,
      recentWindowMinutes: 10 as const,
    }
  }

  return {
    recentAvailability: null,
    recentWindowMinutes: 10 as const,
  }
}

function calculateWindowAvailability(
  group: PerfGroupHealth | undefined,
  windowMinutes: number
) {
  const buckets = group?.buckets ?? []
  const latestEndTs = buckets.at(-1)?.end_ts
  if (!latestEndTs) return null

  const cutoffTs = latestEndTs - windowMinutes * 60
  const totals = buckets
    .filter((bucket) => bucket.end_ts > cutoffTs)
    .reduce(
      (acc, bucket) => {
        acc.requests += bucket.request_count
        acc.successes += bucket.success_count
        return acc
      },
      { requests: 0, successes: 0 }
    )

  if (totals.requests <= 0) return null
  return (totals.successes / totals.requests) * 100
}

function getSortableGroupRatio(ratio: ApiKeyGroupOption['ratio']) {
  if (typeof ratio === 'number' && Number.isFinite(ratio)) return ratio
  const parsedRatio = Number(ratio)
  return Number.isFinite(parsedRatio) ? parsedRatio : Number.POSITIVE_INFINITY
}

function compareGroupOptionsByRatio(
  a: ApiKeyGroupOption,
  b: ApiKeyGroupOption
) {
  const ratioDiff =
    getSortableGroupRatio(a.ratio) - getSortableGroupRatio(b.ratio)
  if (ratioDiff !== 0) return ratioDiff
  return a.label.localeCompare(b.label)
}

export function useApiKeyGroups() {
  const { t } = useTranslation()
  // Fetch groups
  const groupsQuery = useQuery({
    ...userGroupsQueryOptions(true),
    staleTime: 0,
    refetchOnMount: 'always',
  })
  const groupsData = groupsQuery.data

  const { data: groupHealthData } = useQuery({
    queryKey: [
      'perf-group-health',
      GROUP_HEALTH_WINDOW_HOURS,
      GROUP_HEALTH_INTERVAL_MINUTES,
    ],
    queryFn: () =>
      getPerfGroupHealth(
        GROUP_HEALTH_WINDOW_HOURS,
        GROUP_HEALTH_INTERVAL_MINUTES
      ),
    refetchOnMount: 'always',
    refetchOnReconnect: 'always',
    refetchOnWindowFocus: true,
    staleTime: 60 * 1000,
    retry: false,
  })

  const usageQuery = useQuery({
    queryKey: ['group-upstream-usage'],
    queryFn: getGroupUpstreamUsage,
    staleTime: 60 * 1000,
    retry: false,
  })
  const usageByGroup = useMemo(
    () =>
      new Map(
        Object.entries(usageQuery.isError ? {} : (usageQuery.data ?? {}))
      ),
    [usageQuery.data, usageQuery.isError]
  )

  const groupsSource = useMemo<GroupSourceEntry[]>(() => {
    if (Array.isArray(groupsData?.groups)) {
      return groupsData.groups.map((group) => [
        group.name,
        {
          label: group.label,
          desc: group.desc,
          ratio: group.ratio,
          timed_ratio: group.timed_ratio,
          is_auto_group: group.is_auto_group,
          is_combination_group: group.is_combination_group,
          combination_members: group.combination_members,
          auto_group_type: group.auto_group_type,
          models: group.models,
        },
      ])
    }
    return Object.entries(groupsData?.data ?? {}).sort(([aKey, a], [bKey, b]) =>
      compareGroupOptionsByRatio(
        { value: aKey, label: a.label || aKey, ratio: a.ratio },
        { value: bKey, label: b.label || bKey, ratio: b.ratio }
      )
    )
  }, [groupsData])
  const groupHealthMap = useMemo(
    () =>
      new Map(
        (groupHealthData?.data.groups ?? []).map((group) => [
          group.group,
          group,
        ])
      ),
    [groupHealthData]
  )
  const models = useMemo(
    () =>
      Array.from(
        new Set(groupsSource.flatMap(([, info]) => info.models ?? []))
      ).sort(),
    [groupsSource]
  )
  const groups = useMemo<ApiKeyGroupOption[]>(
    () =>
      groupsSource.map(([key, info]) => {
        const health = groupHealthMap.get(key)
        return {
          value: key,
          label: info.is_auto_group
            ? getRuleAutoGroupLabel(key, info.label || key, t)
            : info.label || key,
          desc: info.desc || key,
          ratio: info.ratio,
          timedRatio: info.timed_ratio,
          isAutoGroup: info.is_auto_group,
          isCombinationGroup: info.is_combination_group,
          combinationMembers: info.combination_members,
          autoGroupType: info.auto_group_type,
          models: [...(info.models ?? [])].sort(),
          health: {
            availability24h:
              health && health.request_count > 0 ? health.success_rate : null,
            availability2h: calculateWindowAvailability(health, 120),
            ...calculateRecentAvailability(health),
          },
        }
      }),
    [groupHealthMap, groupsSource, t]
  )
  const backendHasAuto = groups.some((g) => g.value === 'auto')
  const concreteGroups = useMemo(
    () => groups.filter((group) => !group.isAutoGroup),
    [groups]
  )
  const modelCombinationGroupOptions = useMemo(
    () => concreteGroups.filter((group) => !group.isCombinationGroup),
    [concreteGroups]
  )

  return {
    groups,
    models,
    usageByGroup,
    backendHasAuto,
    concreteGroups,
    modelCombinationGroupOptions,
    groupsQuery,
  }
}
