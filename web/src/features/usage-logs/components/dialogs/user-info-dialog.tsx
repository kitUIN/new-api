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
import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Filter } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import {
  formatCompactNumber,
  formatLogQuota,
  formatNumber,
  formatQuota,
} from '@/lib/format'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { getLogStats, getUserInfo } from '../../api'
import { buildTodayUserStatsParams } from '../../lib/utils'
import { useUsageLogsContext } from '../usage-logs-provider'

interface UserInfoDialogProps {
  userId: number | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onFilterUser?: (userId: number) => void
}

function InfoItem(props: { label: string; value: ReactNode }) {
  return (
    <dl className='flex min-w-0 flex-col gap-1.5'>
      <dt className='text-muted-foreground text-xs'>{props.label}</dt>
      <dd className='text-sm font-semibold break-words tabular-nums'>
        {props.value}
      </dd>
    </dl>
  )
}

export function UserInfoDialog(props: UserInfoDialogProps) {
  const { t } = useTranslation()
  const { sensitiveVisible } = useUsageLogsContext()
  const userId = props.userId ?? 0
  const enabled = props.open && userId > 0
  const userQuery = useQuery({
    queryKey: ['usage-log-user', userId],
    queryFn: () => getUserInfo(userId),
    enabled,
    staleTime: 0,
  })
  const userInfo = userQuery.data?.success ? userQuery.data.data : undefined
  const nickname = userInfo?.display_name?.trim()
  const todayParams = buildTodayUserStatsParams(userId)
  const statsQuery = useQuery({
    queryKey: ['usage-logs-stats', 'today', todayParams],
    queryFn: () => getLogStats(todayParams),
    enabled: enabled && !!userInfo,
    staleTime: 0,
  })
  const today = statsQuery.data?.success ? statsQuery.data.data : undefined
  const pendingStat = statsQuery.isLoading ? (
    <Skeleton className='h-5 w-20' />
  ) : (
    t('Not available')
  )

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='max-h-[90dvh] overflow-y-auto sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>{t('User Information')}</DialogTitle>
          <DialogDescription>
            {t('User ID')}: {userId}
          </DialogDescription>
        </DialogHeader>

        {userQuery.isLoading && (
          <div className='flex items-center justify-center py-8'>
            <Spinner />
          </div>
        )}
        {!userQuery.isLoading && !userInfo && (
          <div className='text-muted-foreground py-8 text-center text-sm'>
            {userQuery.data?.message || t('Failed to fetch user information')}
          </div>
        )}
        {userInfo && (
          <div className='flex flex-col gap-4 py-1'>
            {/* Basic Info */}
            <div className='grid grid-cols-2 gap-4 sm:grid-cols-3'>
              <InfoItem
                label={t('Username')}
                value={sensitiveVisible ? userInfo.username : '••••'}
              />
              {nickname && nickname !== userInfo.username && (
                <InfoItem
                  label={t('Nickname')}
                  value={sensitiveVisible ? nickname : '••••'}
                />
              )}
              {userInfo.group && (
                <InfoItem label={t('User Group')} value={userInfo.group} />
              )}
            </div>

            {/* Balance Info */}
            <div className='grid grid-cols-2 gap-4'>
              <InfoItem
                label={t('Balance')}
                value={formatQuota(userInfo.quota)}
              />
              <InfoItem
                label={t('Used Quota')}
                value={formatQuota(userInfo.used_quota)}
              />
            </div>

            {/* Statistics */}
            <div className='grid grid-cols-2 gap-4'>
              <InfoItem
                label={t('Request Count')}
                value={formatCompactNumber(userInfo.request_count)}
              />
              {userInfo.aff_quota !== undefined && userInfo.aff_quota > 0 && (
                <InfoItem
                  label={t('Invitation Quota')}
                  value={formatQuota(userInfo.aff_quota)}
                />
              )}
            </div>

            <div className='grid grid-cols-2 gap-4 border-t pt-4'>
              <InfoItem
                label={t('usageLogs.todayCost')}
                value={today ? formatLogQuota(today.quota) : pendingStat}
              />
              <InfoItem
                label={t('usageLogs.todayUsage')}
                value={
                  today
                    ? `${formatNumber(today.prompt_tokens + today.completion_tokens)} ${t('Tokens')}`
                    : pendingStat
                }
              />
            </div>

            {/* Remark */}
            {userInfo.remark && (
              <InfoItem label={t('Remark')} value={userInfo.remark} />
            )}
          </div>
        )}
        {userInfo && props.onFilterUser && (
          <DialogFooter>
            <Button type='button' onClick={() => props.onFilterUser?.(userId)}>
              <Filter data-icon='inline-start' aria-hidden='true' />
              {t('usageLogs.onlyThisUser')}
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  )
}
