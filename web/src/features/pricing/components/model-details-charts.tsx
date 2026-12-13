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
import { VChart } from '@visactor/react-vchart'
import { useTranslation } from 'react-i18next'
import { useThemeRadiusPx } from '@/lib/theme-radius'
import { useChartTheme } from '@/lib/use-chart-theme'
import { cn } from '@/lib/utils'
import { VCHART_OPTION } from '@/lib/vchart'
import { useThemeCustomization } from '@/context/theme-customization-provider'
import { formatUptimePct } from '@/features/performance-metrics/lib/format'
import {
  formatBucketTime,
  formatBucketTooltip,
  type PerformanceBucket,
} from '../lib/model-performance'

type TrendPoint = {
  ts: number
  value: number | null
  isolated: boolean
}

export function PerformanceTrendChart(props: {
  buckets: PerformanceBucket[]
  metric: 'ttft' | 'successRate'
}) {
  const { t } = useTranslation()
  const { resolvedTheme, themeReady } = useChartTheme()
  const uptime = props.metric === 'successRate'

  const spec = useMemo(() => {
    const dense = props.buckets.length > 60
    const points = props.buckets.map((bucket, i) => {
      const value = bucket[props.metric]
      // A lone sample between two gaps has no line segment to draw.
      const isolated =
        value !== null &&
        props.buckets[i - 1]?.[props.metric] == null &&
        props.buckets[i + 1]?.[props.metric] == null
      return { ts: bucket.ts, value, isolated }
    })
    if (!points.some((point) => point.value !== null)) return null

    const color = uptime ? '#10b981' : '#6366f1'
    const tooltip = {
      title: { value: (point: TrendPoint) => formatBucketTooltip(point.ts) },
      content: [
        {
          key: uptime ? t('Success rate') : t('Average TTFT'),
          value: (point: TrendPoint) => {
            if (point.value == null) return '—'
            if (uptime) return formatUptimePct(point.value)
            return `${Math.round(point.value * 100) / 100} ms`
          },
        },
      ],
    }
    const rateMin = points.reduce(
      (min, point) => Math.min(min, Math.floor(point.value ?? min)),
      95
    )
    return {
      type: 'line' as const,
      data: [{ id: props.metric, values: points }],
      // The label is not a dimension: distinct minutes (and DST repeats)
      // must stay distinct even when their local clock labels coincide.
      xField: 'ts',
      yField: 'value',
      invalidType: 'break',
      animation: !dense,
      line: { style: { stroke: color, lineWidth: dense ? 1.5 : 2 } },
      point: {
        visible: !dense || points.some((point) => point.isolated),
        style: {
          size: (point: TrendPoint) => {
            if (!dense) return 5
            return point.isolated ? 4 : 0
          },
          stroke: '#ffffff',
          lineWidth: dense ? 0 : 1,
          fill: (point: TrendPoint) => {
            if (!uptime || point.value == null) return color
            if (point.value < 99) return '#ef4444'
            if (point.value < 99.9) return '#f59e0b'
            return color
          },
        },
      },
      // A hidden body-mounted tooltip can retain desktop coordinates on resize.
      tooltip: {
        renderMode: 'canvas',
        confine: true,
        mark: tooltip,
        dimension: tooltip,
      },
      dataZoom: dense
        ? [
            {
              orient: 'bottom',
              start: 0,
              end: 1,
              height: 20,
              showDetail: false,
            },
          ]
        : undefined,
      axes: [
        {
          orient: 'bottom',
          type: 'band',
          sampling: true,
          label: {
            formatMethod: (ts: number | string) => formatBucketTime(Number(ts)),
            style: { fill: 'currentColor', fontSize: 10 },
            autoHide: true,
            autoHideSeparation: 24,
            autoRotate: false,
          },
          tick: {
            visible: false,
            tickCount: ({ axisLength }: { axisLength: number }) =>
              Math.max(2, Math.min(14, Math.floor(axisLength / 60))),
          },
        },
        {
          orient: 'left',
          ...(uptime && { min: rateMin, max: 100, zero: false }),
          label: {
            formatMethod: (value: number | string) =>
              uptime ? `${value}%` : `${value} ms`,
            style: { fill: 'currentColor', fontSize: 10 },
          },
          grid: { visible: true, style: { lineDash: [3, 3] } },
        },
      ],
    }
  }, [props.buckets, props.metric, t, uptime])

  if (!spec) {
    return (
      <div className='text-muted-foreground flex h-48 items-center justify-center rounded-lg border text-xs'>
        {uptime
          ? t('No uptime data available')
          : t('No latency data available')}
      </div>
    )
  }

  return (
    <div className='relative h-64 min-w-0 overflow-hidden sm:h-72'>
      {themeReady && (
        <VChart
          key={`${props.metric}-${resolvedTheme}`}
          spec={{
            ...spec,
            theme: resolvedTheme === 'dark' ? 'dark' : 'light',
            background: 'transparent',
          }}
          option={VCHART_OPTION}
        />
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Throughput by group (horizontal bar)
// ---------------------------------------------------------------------------

export function ThroughputBarChart(props: {
  rows: { group: string; throughput_tps: number }[]
  className?: string
}) {
  const { t } = useTranslation()
  const { resolvedTheme, themeReady } = useChartTheme()
  const { customization } = useThemeCustomization()
  const barRadius = useThemeRadiusPx(
    '--radius-sm',
    `${customization.preset}:${customization.radius}`
  )

  const filtered = useMemo(
    () => props.rows.filter((r) => r.throughput_tps > 0),
    [props.rows]
  )

  const spec = useMemo(() => {
    if (filtered.length === 0) return null
    return {
      type: 'bar' as const,
      direction: 'horizontal' as const,
      data: [{ id: 'tput', values: filtered.map((r) => ({ ...r })) }],
      xField: 'throughput_tps',
      yField: 'group',
      bar: {
        style: {
          fill: '#6366f1',
          ...(barRadius == null ? {} : { cornerRadius: barRadius }),
        },
      },
      label: {
        visible: true,
        position: 'right',
        style: { fontSize: 11, fill: 'currentColor' },
        formatMethod: (text: string) => `${text} t/s`,
      },
      axes: [
        {
          orient: 'left',
          label: { style: { fill: 'currentColor', fontSize: 10 } },
          tick: { visible: false },
        },
        {
          orient: 'bottom',
          label: { style: { fill: 'currentColor', fontSize: 10 } },
          grid: { visible: true, style: { lineDash: [3, 3] } },
        },
      ],
      tooltip: {
        mark: {
          title: { value: (d: { group: string }) => d.group },
          content: [
            {
              key: t('Throughput'),
              value: (d: { throughput_tps: number }) =>
                `${d.throughput_tps.toFixed(1)} t/s`,
            },
          ],
        },
      },
    }
  }, [barRadius, filtered, t])

  if (filtered.length === 0) {
    return null
  }

  return (
    <div className={cn('h-48 sm:h-56', props.className)}>
      {themeReady && spec && (
        <VChart
          key={`tput-${resolvedTheme}`}
          spec={{
            ...spec,
            theme: resolvedTheme === 'dark' ? 'dark' : 'light',
            background: 'transparent',
          }}
          option={VCHART_OPTION}
        />
      )}
    </div>
  )
}
