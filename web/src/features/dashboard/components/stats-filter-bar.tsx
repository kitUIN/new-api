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
import { type ReactNode, useMemo } from 'react'
import { Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatUserLabel } from '@/lib/user-identity'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { CompactDateTimeRangePicker } from '@/components/compact-date-time-range-picker'
import { OptionCombobox } from '@/components/option-combobox'
import { UserAvatar } from '@/components/user-identity'
import { STATS_PERIODS } from '../constants'
import {
  getStatsTimeRange,
  type StatsFilters,
  toUnixTimeRange,
} from '../lib/filters'
import type { GroupQuotaUserItem } from '../types'

export interface StatsPanelProps {
  isAdmin: boolean
  filters: StatsFilters
  onChange: (filters: StatsFilters) => void
}

export function StatsFilterBar(
  props: StatsPanelProps & {
    users?: GroupQuotaUserItem[]
    children?: ReactNode
  }
) {
  const { t } = useTranslation()
  const filters = props.filters
  const selectedUser = filters.user
  const userOptions = useMemo(() => {
    if (!props.isAdmin) return []
    const users = (props.users ?? [])
      .filter((user) => user.user_id > 0)
      .sort(
        (a, b) =>
          (b.quota ?? 0) - (a.quota ?? 0) ||
          a.username.localeCompare(b.username)
      )
    // Keep an explicit user filter even when the new period has no usage.
    if (
      selectedUser &&
      !users.some((user) => user.user_id === selectedUser.user_id)
    ) {
      users.unshift(selectedUser)
    }
    return [
      {
        value: 'all',
        label: t('All users'),
        icon: <Users className='text-muted-foreground size-4' />,
      },
      ...users.map((user) => ({
        value: String(user.user_id),
        label: formatUserLabel(user.display_name, user.username, user.user_id),
        icon: (
          <UserAvatar
            displayName={user.display_name}
            username={user.username}
            userId={user.user_id}
            qqId={user.qq_id}
            className='size-5'
          />
        ),
      })),
    ]
  }, [props.isAdmin, props.users, selectedUser, t])

  function changePeriod(value: string) {
    const period = STATS_PERIODS.find((item) => item.value === value)?.value
    if (!period) return
    const timeRange =
      period === 'custom'
        ? toUnixTimeRange(filters.customRange)
        : getStatsTimeRange(period)
    props.onChange({ ...filters, period, timeRange })
  }

  return (
    <>
      <Tabs
        value={filters.period}
        onValueChange={changePeriod}
        className='max-w-full'
      >
        <TabsList
          aria-label={t('Date Range')}
          className='max-w-full flex-wrap justify-start group-data-horizontal/tabs:h-auto'
        >
          {STATS_PERIODS.map((period) => (
            <TabsTrigger
              key={period.value}
              value={period.value}
              className='h-8 px-1 text-xs sm:h-7 sm:px-2.5'
            >
              {t(period.labelKey)}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>
      {filters.period === 'custom' && (
        <CompactDateTimeRangePicker
          start={filters.customRange.start}
          end={filters.customRange.end}
          onChange={({ start, end }) => {
            if (!start || !end || start > end) return
            const customRange = { start, end }
            props.onChange({
              ...filters,
              customRange,
              timeRange: toUnixTimeRange(customRange),
            })
          }}
          className='h-8 w-auto max-w-full text-xs'
        />
      )}
      {props.children}
      {props.isAdmin && (
        <div className='flex items-center gap-2'>
          <label
            htmlFor='stats-user-filter'
            className='text-xs font-medium whitespace-nowrap'
          >
            {t('User')}
          </label>
          <OptionCombobox
            id='stats-user-filter'
            options={userOptions}
            value={String(selectedUser?.user_id ?? 'all')}
            onValueChange={(value) => {
              if (value === String(selectedUser?.user_id)) return
              const user = props.users?.find(
                (item) => String(item.user_id) === value
              )
              props.onChange({ ...filters, user })
            }}
            searchPlaceholder={t('Select user')}
            emptyText={t('No users found')}
            className='h-8 w-56 text-xs'
          />
        </div>
      )}
    </>
  )
}
