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
import { Gauge, HeartPulse, Timer, Zap } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { GroupBadge } from '@/components/group-badge'
import { getPerfMetrics } from '@/features/performance-metrics/api'
import {
  formatLatency,
  formatThroughput,
  formatUptimePct,
} from '@/features/performance-metrics/lib/format'
import {
  bucketMinutes,
  buildPerformanceBuckets,
  isSuccessRate,
  type ModelPerformanceData,
  summarizePerformance,
} from '../lib/model-performance'
import type { PricingModel } from '../types'
import { PerformanceTrendChart } from './model-details-charts'
import { UptimeSparkline } from './model-details-uptime-sparkline'

function StatCard(props: {
  icon: React.ComponentType<{ className?: string }>
  label: string
  value: string
  title?: string
  className?: string
}) {
  const Icon = props.icon
  return (
    <div
      className='bg-background flex min-w-0 flex-col gap-1 rounded-lg border p-3'
      title={props.title}
    >
      <span className='text-muted-foreground inline-flex items-center gap-1.5 text-[10px] font-medium tracking-wider uppercase'>
        <Icon className='size-3 shrink-0' />
        {props.label}
      </span>
      <span
        className={cn(
          'text-foreground mt-auto font-mono text-base font-semibold tabular-nums @2xl/details:text-lg',
          props.className
        )}
      >
        {props.value}
      </span>
    </div>
  )
}

export function ModelDetailsPerformance(props: {
  model: PricingModel
  summaryOnly?: boolean
}) {
  const { t } = useTranslation()
  const metricsQuery = useQuery({
    queryKey: ['perf-metrics', props.model.model_name],
    queryFn: () => getPerfMetrics(props.model.model_name, 24),
    staleTime: 60 * 1000,
  })
  const data: ModelPerformanceData | undefined = metricsQuery.data?.data
  const summary = summarizePerformance(data)
  const rate = summary.success_rate
  const validRate = isSuccessRate(rate)

  if (!props.summaryOnly && !data?.summary && !data?.groups?.length) {
    return (
      <div className='text-muted-foreground rounded-lg border p-6 text-center text-sm'>
        {t('Performance data is not yet available for this model.')}
      </div>
    )
  }

  return (
    <div className='flex flex-col gap-4'>
      <div className='grid grid-cols-2 gap-2 @xl/details:grid-cols-4'>
        <StatCard
          icon={Gauge}
          label='TPS'
          title={t('Sustained tokens per second')}
          value={formatThroughput(summary.avg_tps)}
        />
        <StatCard
          icon={Zap}
          label='TTFT'
          title={t('Average first-token latency')}
          value={formatLatency(summary.avg_ttft_ms ?? Number.NaN)}
        />
        <StatCard
          icon={Timer}
          label={t('Average latency')}
          value={formatLatency(summary.avg_latency_ms)}
        />
        <StatCard
          icon={HeartPulse}
          label={t('Success rate')}
          value={validRate ? formatUptimePct(rate) : '—'}
          className={cn(
            validRate && rate < 99 && 'text-amber-600 dark:text-amber-400',
            validRate &&
              rate >= 99.9 &&
              'text-emerald-600 dark:text-emerald-400'
          )}
        />
      </div>
      {!props.summaryOnly && data && data.groups?.length > 0 && (
        <PerformanceBreakdown data={data} />
      )}
    </div>
  )
}

function PerformanceBreakdown(props: { data: ModelPerformanceData }) {
  const { t } = useTranslation()
  const minutes = bucketMinutes(props.data.series_schema)
  const buckets = useMemo(
    () => buildPerformanceBuckets(props.data.groups, minutes),
    [props.data.groups, minutes]
  )
  const incidentCount = buckets.filter(
    (bucket) => bucket.successRate !== null && bucket.successRate < 100
  ).length
  const headerCellClass =
    'text-muted-foreground py-2 text-[10px] font-medium tracking-wider uppercase'

  return (
    <>
      <section>
        <SectionHeader
          icon={HeartPulse}
          title={t('Per-group performance')}
          description={t('Average latency, TTFT, TPS, and success rate')}
        />
        <div className='overflow-x-auto rounded-lg border'>
          <Table className='text-sm'>
            <TableHeader>
              <TableRow className='hover:bg-transparent'>
                <TableHead className={headerCellClass}>{t('Group')}</TableHead>
                <TableHead className={`${headerCellClass} text-right`}>
                  TPS
                </TableHead>
                <TableHead className={`${headerCellClass} text-right`}>
                  {t('Average TTFT')}
                </TableHead>
                <TableHead className={`${headerCellClass} text-right`}>
                  {t('Average latency')}
                </TableHead>
                <TableHead
                  className={`${headerCellClass} min-w-[180px] text-left`}
                >
                  {t('Success rate')}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {props.data.groups.map((perf) => (
                <TableRow key={perf.group}>
                  <TableCell className='py-2.5'>
                    <GroupBadge group={perf.group} size='sm' />
                  </TableCell>
                  <TableCell className='py-2.5 text-right font-mono'>
                    {formatThroughput(perf.avg_tps)}
                  </TableCell>
                  <TableCell className='py-2.5 text-right font-mono'>
                    {formatLatency(perf.avg_ttft_ms)}
                  </TableCell>
                  <TableCell className='text-muted-foreground py-2.5 text-right font-mono'>
                    {formatLatency(perf.avg_latency_ms)}
                  </TableCell>
                  <TableCell className='py-2.5'>
                    <UptimeSparkline group={perf} buckets={buckets} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      </section>

      <section>
        <SectionHeader
          icon={Timer}
          title={t('Latency trend (last 24h)')}
          description={t('Average TTFT')}
          minutes={minutes}
        />
        <PerformanceTrendChart buckets={buckets} metric='ttft' />
      </section>

      <section>
        <SectionHeader
          icon={HeartPulse}
          title={t('Availability (last 24h)')}
          description={
            incidentCount > 0
              ? t(
                  'Request success rate; {{incidents}} incident buckets in the last 24 hours',
                  { incidents: incidentCount }
                )
              : t('Request success rate sampled over the last 24 hours')
          }
          minutes={minutes}
        />
        <PerformanceTrendChart buckets={buckets} metric='successRate' />
      </section>
    </>
  )
}

function SectionHeader(props: {
  icon: React.ComponentType<{ className?: string }>
  title: string
  description: string
  minutes?: number
}) {
  const { t } = useTranslation()
  const Icon = props.icon
  let interval: string | undefined
  if (props.minutes === 1) interval = t('1 minute')
  if (props.minutes === 5) interval = t('5 minutes')
  if (props.minutes === 10) interval = t('10 minutes')
  if (props.minutes === 60) interval = t('1 hour')

  return (
    <div className='mb-2 flex flex-wrap items-center justify-between gap-2'>
      <div className='flex min-w-0 items-center gap-2'>
        <Icon className='text-muted-foreground/70 size-3.5 shrink-0' />
        <div className='min-w-0'>
          <div className='text-foreground text-sm font-semibold'>
            {props.title}
          </div>
          <p className='text-muted-foreground text-xs'>{props.description}</p>
        </div>
      </div>
      {interval && (
        <span className='text-muted-foreground text-xs'>
          {t('Time Granularity')}: {interval}
        </span>
      )}
    </div>
  )
}
