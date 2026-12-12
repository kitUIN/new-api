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
import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { VChart } from '@visactor/react-vchart'
import { Users, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { TimeGranularity } from '@/lib/time'
import { VCHART_OPTION } from '@/lib/vchart'
import { useThemeCustomization } from '@/context/theme-customization-provider'
import { useTheme } from '@/context/theme-provider'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getUserQuotaDataByUsers } from '@/features/dashboard/api'
import { TIME_GRANULARITY_OPTIONS } from '@/features/dashboard/constants'
import {
  getUserTrendGranularity,
  processUserChartData,
  saveUserTrendGranularity,
} from '@/features/dashboard/lib'
import { StatsFilterBar, type StatsPanelProps } from '../stats-filter-bar'
import { UserConsumptionRanking } from './user-consumption-ranking'

let themeManagerPromise: Promise<
  (typeof import('@visactor/vchart'))['ThemeManager']
> | null = null

const TOP_USER_LIMIT_OPTIONS = [5, 10, 20, 50, 'all'] as const

export function UserCharts(props: StatsPanelProps) {
  const { t } = useTranslation()
  const { resolvedTheme } = useTheme()
  const { customization } = useThemeCustomization()
  const [themeReady, setThemeReady] = useState(false)
  const timeRange = props.filters.timeRange
  const selectedUserId = props.filters.user?.user_id

  const [timeGranularity, setTimeGranularity] = useState(
    getUserTrendGranularity
  )
  const [topUserLimit, setTopUserLimit] = useState<number | 'all'>(10)

  useEffect(() => {
    const updateTheme = async () => {
      setThemeReady(false)
      if (!themeManagerPromise) {
        themeManagerPromise = import('@visactor/vchart').then(
          (m) => m.ThemeManager
        )
      }
      const ThemeManager = await themeManagerPromise
      ThemeManager.setCurrentTheme(resolvedTheme === 'dark' ? 'dark' : 'light')
      setThemeReady(true)
    }
    updateTheme()
  }, [resolvedTheme])

  const {
    data: userData,
    isLoading,
    isFetching,
  } = useQuery({
    queryKey: ['dashboard', 'user-quota', timeRange],
    queryFn: () => getUserQuotaDataByUsers(timeRange),
    select: (res) => (res.success ? res.data : []),
    staleTime: 60_000,
    enabled: props.isAdmin,
  })

  const chartData = useMemo(
    () =>
      processUserChartData(
        userData ?? [],
        timeGranularity,
        t,
        topUserLimit,
        customization.preset,
        selectedUserId
      ),
    [
      userData,
      timeGranularity,
      t,
      topUserLimit,
      customization.preset,
      selectedUserId,
    ]
  )

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-center gap-1.5 pb-1 sm:gap-2'>
        <StatsFilterBar {...props} users={chartData.users}>
          <Tabs
            value={String(topUserLimit)}
            onValueChange={(value) =>
              setTopUserLimit(value === 'all' ? 'all' : Number(value))
            }
            className='max-w-full'
          >
            <TabsList
              aria-label={t('Top Users')}
              className='max-w-full flex-wrap justify-start group-data-horizontal/tabs:h-auto'
            >
              <span className='text-muted-foreground px-2 text-xs font-medium whitespace-nowrap'>
                {t('Top Users')}
              </span>
              {TOP_USER_LIMIT_OPTIONS.map((limit) => (
                <TabsTrigger
                  key={limit}
                  value={String(limit)}
                  className='h-8 px-1.5 text-xs sm:h-7 sm:px-2.5'
                >
                  {limit === 'all'
                    ? t('All')
                    : t('Top {{count}}', { count: limit })}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
        </StatsFilterBar>
        {isFetching && (
          <Loader2 className='text-muted-foreground size-4 animate-spin' />
        )}
      </div>

      <div className='overflow-hidden rounded-lg border'>
        <div className='flex items-center gap-2 border-b px-3 py-2 sm:px-5 sm:py-3'>
          <Users className='text-muted-foreground/60 size-4' />
          <h3 className='text-sm font-semibold'>
            {t('User Consumption Ranking')}
          </h3>
        </div>
        <div className='h-[300px] p-1.5 sm:h-96 sm:p-2'>
          {isLoading ? (
            <Skeleton className='h-full w-full' />
          ) : (
            <UserConsumptionRanking rows={chartData.ranking} />
          )}
        </div>
      </div>

      <div className='overflow-hidden rounded-lg border'>
        <div className='flex flex-wrap items-center gap-2 border-b px-3 py-2 sm:px-5 sm:py-3'>
          <Users className='text-muted-foreground/60 size-4' />
          <h3 className='text-sm font-semibold'>
            {t('User Consumption Trend')}
          </h3>
          <Tabs
            value={timeGranularity}
            onValueChange={(value) => {
              const granularity = value as TimeGranularity
              setTimeGranularity(granularity)
              saveUserTrendGranularity(granularity)
            }}
            className='ml-auto'
          >
            <TabsList aria-label={t('Time Granularity')}>
              {TIME_GRANULARITY_OPTIONS.map((opt) => (
                <TabsTrigger
                  key={opt.value}
                  value={opt.value}
                  className='px-2.5 text-xs'
                >
                  {t(opt.label)}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
        </div>
        <div className='h-[300px] p-1.5 sm:h-96 sm:p-2'>
          {isLoading || !themeReady ? (
            <Skeleton className='h-full w-full' />
          ) : (
            <VChart
              key={`user-trend-${topUserLimit}-${resolvedTheme}-${customization.preset}`}
              spec={{
                ...chartData.spec_user_trend,
                theme: resolvedTheme === 'dark' ? 'dark' : 'light',
                background: 'transparent',
              }}
              option={VCHART_OPTION}
            />
          )}
        </div>
      </div>
    </div>
  )
}
