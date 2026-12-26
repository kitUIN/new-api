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
import { dataScheme as vchartDefaultDataScheme } from '@visactor/vchart/esm/theme/color-scheme/builtin/default'
import {
  startOfDay,
  startOfHour,
  startOfWeek,
  subDays,
  subHours,
  subWeeks,
} from 'date-fns'
import { getCurrencyDisplay } from '@/lib/currency'
import { formatPercent } from '@/lib/format'
import { formatChartTime, type TimeGranularity } from '@/lib/time'
import { getUserDisplayName } from '@/lib/user-identity'
import { MAX_CHART_TREND_POINTS } from '@/features/dashboard/constants'
import type {
  QuotaDataItem,
  ProcessedChartData,
  ProcessedUserChartData,
  UserConsumptionRow,
} from '@/features/dashboard/types'
import { getQuotaDataTokenBreakdown } from './stats'

type TFunction = (key: string) => string
type DistributionPoint = {
  Time: string
  Model: string
  rawQuota: number
  Tokens: number
  PromptTokens: number
  CompletionTokens: number
  CacheReadTokens: number
  CacheWriteTokens: number
  CacheHitRate?: number | null
  TimeSum: number
}

function cacheHitRate(read: number, input: number): number | null {
  return input > 0 ? (read / input) * 100 : null
}

type TooltipLineItem = {
  key: string
  value: string | number
  datum?: DistributionPoint
  hasShape?: boolean
  shapeType?: string
  shapeFill?: string
  shapeStroke?: string
  shapeSize?: number
}

const THEME_CHART_COLOR_VARIABLES = [
  '--chart-1',
  '--chart-2',
  '--chart-3',
  '--chart-4',
  '--chart-5',
] as const

function getThemeChartColors(themeKey?: string): string[] {
  if (typeof document === 'undefined') return []
  void themeKey

  const bodyStyle = window.getComputedStyle(document.body)
  const rootStyle = window.getComputedStyle(document.documentElement)

  return THEME_CHART_COLOR_VARIABLES.map((name) => {
    return (
      bodyStyle.getPropertyValue(name) || rootStyle.getPropertyValue(name)
    ).trim()
  }).filter(Boolean)
}

function getVChartDefaultColors(domainLength: number, themeKey?: string) {
  const themeColors = getThemeChartColors(themeKey)
  if (themeColors.length > 0) {
    return Array.from(
      { length: Math.max(domainLength, themeColors.length) },
      (_, index) => themeColors[index % themeColors.length]
    )
  }

  const scheme =
    vchartDefaultDataScheme.find(
      (item) => !item.maxDomainLength || domainLength <= item.maxDomainLength
    ) ?? vchartDefaultDataScheme[vchartDefaultDataScheme.length - 1]

  return scheme.scheme
}

function renderQuotaCompat(rawQuota: number, digits = 4): string {
  const { meta } = getCurrencyDisplay()
  const usd = rawQuota
  const rate = 'exchangeRate' in meta ? meta.exchangeRate : 1
  const symbol = 'symbol' in meta ? meta.symbol : '$'
  const value = usd * rate
  const fixed = value.toFixed(digits)
  if (parseFloat(fixed) === 0 && rawQuota > 0 && value > 0) {
    return symbol + Math.pow(10, -digits).toFixed(digits)
  }
  return symbol + fixed
}

/**
 * Process and aggregate chart data
 */
export function processChartData(
  data: QuotaDataItem[],
  timeGranularity: TimeGranularity = 'day',
  t?: TFunction,
  themeKey?: string,
  chartCornerRadius?: number
): ProcessedChartData {
  const tt: TFunction = t ?? ((x) => x)
  const otherLabel = tt('Other')

  const formatInt = (value: number) =>
    Intl.NumberFormat(undefined, { maximumFractionDigits: 0 }).format(value)
  const formatQuotaValue = (value: number) => renderQuotaCompat(value, 4)
  const formatQuotaTotal = (value: number) => renderQuotaCompat(value, 2)

  const isOtherTooltipKey = (key: string) =>
    key === 'Other' || key === otherLabel

  const makeDistributionTooltip = (showCache: boolean) => {
    const content = [
      { key: tt('Model'), value: (d: DistributionPoint) => d.Model },
      {
        key: tt('Total tokens'),
        value: (d: DistributionPoint) => formatInt(d.Tokens),
      },
      {
        key: tt('Total input'),
        value: (d: DistributionPoint) => formatInt(d.PromptTokens),
      },
      {
        key: tt('Cache Read'),
        value: (d: DistributionPoint) => formatInt(d.CacheReadTokens),
      },
      {
        key: tt('Cache Write'),
        value: (d: DistributionPoint) => formatInt(d.CacheWriteTokens),
      },
      {
        key: tt('Output Tokens'),
        value: (d: DistributionPoint) => formatInt(d.CompletionTokens),
      },
      {
        key: tt('Total cost'),
        value: (d: DistributionPoint) => formatQuotaValue(d.rawQuota),
      },
    ]
    if (showCache) {
      content.push({
        key: tt('usageLogs.cacheHitRate'),
        value: (d: DistributionPoint) => formatPercent(d.CacheHitRate),
      })
    }
    return {
      mark: { content },
      dimension: {
        content: [
          {
            key: (datum: DistributionPoint) => datum.Model,
            value: (datum: DistributionPoint) => datum.Tokens,
          },
        ],
        updateContent: (items: TooltipLineItem[]) => {
          const models = items.filter((item) => !isOtherTooltipKey(item.key))
          const other = items.filter((item) => isOtherTooltipKey(item.key))
          models.sort((a, b) => Number(b.value) - Number(a.value))
          const rows = [...models, ...other].map((item) => {
            const tokens = formatInt(Number(item.value) || 0)
            return {
              ...item,
              value: showCache
                ? `${tokens} · ${formatPercent(item.datum?.CacheHitRate)}`
                : tokens,
            }
          })
          return [
            {
              key: tt('Total tokens'),
              value: formatInt(items[0]?.datum?.TimeSum ?? 0),
            },
            ...rows,
          ]
        },
      },
    }
  }

  if (!data || data.length === 0) {
    return {
      spec_pie: {
        type: 'pie',
        data: [{ id: 'id0', values: [] }],
        outerRadius: 0.8,
        innerRadius: 0.5,
        padAngle: 0.6,
        valueField: 'value',
        categoryField: 'type',
        title: {
          visible: true,
          text: tt('Call Count Distribution'),
          subtext: tt('No data available'),
        },
        legends: { visible: false },
        label: { visible: false },
        tooltip: {
          mark: {
            content: [],
          },
        },
      },
      distribution: null,
      cacheHitRateDisplay: tt('No data available'),
      spec_model_line: {
        type: 'area',
        data: [{ id: 'lineData', values: [] }],
        xField: 'Time',
        yField: 'Count',
        seriesField: 'Model',
        legends: { visible: true, selectMode: 'single' },
        title: {
          visible: true,
          text: tt('Call Trend'),
        },
      },
      spec_rank_bar: {
        type: 'bar',
        data: [{ id: 'rankData', values: [] }],
        xField: 'Model',
        yField: 'Count',
        seriesField: 'Model',
        legends: { visible: true, selectMode: 'single' },
        title: {
          visible: true,
          text: tt('Call Count Ranking'),
        },
      },
      totalQuotaDisplay: formatQuotaTotal(0),
      totalCountDisplay: formatInt(0),
      totalTokensDisplay: formatInt(0),
    }
  }

  type ModelUsageStats = {
    quota: number
    count: number
    tokens: number
    promptTokens: number
    completionTokens: number
    cacheReadTokens: number
    cacheWriteTokens: number
  }

  const emptyModelUsageStats = (): ModelUsageStats => ({
    quota: 0,
    count: 0,
    tokens: 0,
    promptTokens: 0,
    completionTokens: 0,
    cacheReadTokens: 0,
    cacheWriteTokens: 0,
  })

  // Aggregate all metrics by time and model
  const timeModelMap = new Map<number, Map<string, ModelUsageStats>>()
  const modelTotalsMap = new Map<string, ModelUsageStats>()
  let totalPromptTokens = 0
  let totalCacheReadTokens = 0

  data.forEach((item) => {
    const timeKey = getChartTimeBucket(item.created_at, timeGranularity)
    const model = item.model_name || 'Unknown'
    const quota = Number(item.quota) || 0
    const count = Number(item.count) || 0
    const tokens = getQuotaDataTokenBreakdown(item)
    totalPromptTokens += tokens.promptTokens
    totalCacheReadTokens += tokens.cacheReadTokens

    // Aggregate by time and model
    if (!timeModelMap.has(timeKey)) {
      timeModelMap.set(timeKey, new Map())
    }
    const modelMap = timeModelMap.get(timeKey)!
    const existing = modelMap.get(model) || emptyModelUsageStats()
    modelMap.set(model, {
      quota: existing.quota + quota,
      count: existing.count + count,
      tokens: existing.tokens + tokens.tokenUsed,
      promptTokens: existing.promptTokens + tokens.promptTokens,
      completionTokens: existing.completionTokens + tokens.completionTokens,
      cacheReadTokens: existing.cacheReadTokens + tokens.cacheReadTokens,
      cacheWriteTokens: existing.cacheWriteTokens + tokens.cacheWriteTokens,
    })

    // Calculate totals
    const totalExisting = modelTotalsMap.get(model) || emptyModelUsageStats()
    modelTotalsMap.set(model, {
      quota: totalExisting.quota + quota,
      count: totalExisting.count + count,
      tokens: totalExisting.tokens + tokens.tokenUsed,
      promptTokens: totalExisting.promptTokens + tokens.promptTokens,
      completionTokens:
        totalExisting.completionTokens + tokens.completionTokens,
      cacheReadTokens: totalExisting.cacheReadTokens + tokens.cacheReadTokens,
      cacheWriteTokens:
        totalExisting.cacheWriteTokens + tokens.cacheWriteTokens,
    })
  })

  const allModels = Array.from(modelTotalsMap.keys())
  const sortedModels = [...allModels].sort()
  const modelColorDomain = Array.from(new Set([...sortedModels, otherLabel]))
  const modelColorRange = getVChartDefaultColors(
    modelColorDomain.length,
    themeKey
  )
  const modelColor = {
    type: 'ordinal',
    domain: modelColorDomain,
    range: modelColorRange,
  }

  // Pad sparse charts without replacing earlier buckets that contain usage.
  const times = new Set(timeModelMap.keys())
  if (times.size < MAX_CHART_TREND_POINTS) {
    const last = Math.max(...times) * 1000
    const subtract = { hour: subHours, day: subDays, week: subWeeks }[
      timeGranularity
    ]
    for (
      let i = 1;
      i < MAX_CHART_TREND_POINTS && times.size < MAX_CHART_TREND_POINTS;
      i++
    ) {
      times.add(subtract(last, i).getTime() / 1000)
    }
  }
  const sortedTimes = [...times].sort((a, b) => a - b)
  const showYear =
    new Date(sortedTimes[0] * 1000).getFullYear() !==
    new Date(sortedTimes[sortedTimes.length - 1] * 1000).getFullYear()
  const chartTimes = sortedTimes.map((timestamp) => {
    const year = showYear ? `${new Date(timestamp * 1000).getFullYear()}-` : ''
    return {
      time: year + formatChartTime(timestamp, timeGranularity),
      modelMap: timeModelMap.get(timestamp),
    }
  })

  const totalTimes = Array.from(modelTotalsMap.values()).reduce(
    (sum, x) => sum + (Number(x.count) || 0),
    0
  )
  const totalQuotaRaw = Array.from(modelTotalsMap.values()).reduce(
    (sum, x) => sum + (Number(x.quota) || 0),
    0
  )
  const totalTokensRaw = Array.from(modelTotalsMap.values()).reduce(
    (sum, x) => sum + (Number(x.tokens) || 0),
    0
  )

  // Pie chart (model call count proportion)
  const pieValues = Array.from(modelTotalsMap.entries())
    .map(([model, stats]) => ({
      type: model,
      value: Number(stats.count) || 0,
    }))
    .sort((a, b) => b.value - a.value)

  // Stacked bar: model token distribution.
  const totalCacheRate = cacheHitRate(totalCacheReadTokens, totalPromptTokens)
  const barValues: DistributionPoint[] = []

  chartTimes.forEach(({ time, modelMap }) => {
    let timeData = sortedModels.map((model) => {
      const stats = modelMap?.get(model)
      const rawQuota = Number(stats?.quota) || 0
      const tokens = Number(stats?.tokens) || 0
      return {
        Time: time,
        Model: model,
        rawQuota,
        Tokens: tokens,
        PromptTokens: Number(stats?.promptTokens) || 0,
        CompletionTokens: Number(stats?.completionTokens) || 0,
        CacheReadTokens: Number(stats?.cacheReadTokens) || 0,
        CacheWriteTokens: Number(stats?.cacheWriteTokens) || 0,
        TimeSum: 0,
      }
    })

    const timeSum = timeData.reduce((sum, item) => sum + item.Tokens, 0)
    timeData.sort((a, b) => b.Tokens - a.Tokens)
    timeData = timeData.map((item) => ({ ...item, TimeSum: timeSum }))
    barValues.push(...timeData)
  })

  // Both lines use the same top models and aggregate the rest before computing rates.
  const MAX_LINE_MODELS = 15
  const rankedTokenModels = Array.from(modelTotalsMap.entries())
    .map(([model, stats]) => ({
      Model: model,
      Tokens: Number(stats.tokens) || 0,
    }))
    .sort((a, b) => b.Tokens - a.Tokens)
  const topLineModels = new Set(
    rankedTokenModels.slice(0, MAX_LINE_MODELS).map((m) => m.Model)
  )

  const lineValues: DistributionPoint[] = []
  chartTimes.forEach(({ time, modelMap }) => {
    const buckets = new Map<
      string,
      {
        rawQuota: number
        tokens: number
        promptTokens: number
        completionTokens: number
        cacheReadTokens: number
        cacheWriteTokens: number
      }
    >()
    let timeSum = 0
    sortedModels.forEach((model) => {
      const stats = modelMap?.get(model)
      const rawQuota = Number(stats?.quota) || 0
      const tokens = Number(stats?.tokens) || 0
      timeSum += tokens
      const key = topLineModels.has(model) ? model : otherLabel
      const prev = buckets.get(key) || {
        rawQuota: 0,
        tokens: 0,
        promptTokens: 0,
        completionTokens: 0,
        cacheReadTokens: 0,
        cacheWriteTokens: 0,
      }
      buckets.set(key, {
        rawQuota: prev.rawQuota + rawQuota,
        tokens: prev.tokens + tokens,
        promptTokens: prev.promptTokens + (Number(stats?.promptTokens) || 0),
        completionTokens:
          prev.completionTokens + (Number(stats?.completionTokens) || 0),
        cacheReadTokens:
          prev.cacheReadTokens + (Number(stats?.cacheReadTokens) || 0),
        cacheWriteTokens:
          prev.cacheWriteTokens + (Number(stats?.cacheWriteTokens) || 0),
      })
    })
    for (const [model, vals] of buckets) {
      lineValues.push({
        Time: time,
        Model: model,
        rawQuota: vals.rawQuota,
        Tokens: vals.tokens,
        PromptTokens: vals.promptTokens,
        CompletionTokens: vals.completionTokens,
        CacheReadTokens: vals.cacheReadTokens,
        CacheHitRate: cacheHitRate(vals.cacheReadTokens, vals.promptTokens),
        CacheWriteTokens: vals.cacheWriteTokens,
        TimeSum: timeSum,
      })
    }
  })

  // Line chart: model call trend (top models + "Other" bucket)
  const MAX_TREND_MODELS = 20
  const rankedTrendModels = Array.from(modelTotalsMap.entries())
    .map(([model, stats]) => ({
      Model: model,
      Count: Number(stats.count) || 0,
    }))
    .sort((a, b) => b.Count - a.Count)
  const topTrendModels = rankedTrendModels
    .slice(0, MAX_TREND_MODELS)
    .map((item) => item.Model)
  const otherTrendModels = rankedTrendModels
    .slice(MAX_TREND_MODELS)
    .map((item) => item.Model)

  const modelLineValues: Array<{
    Time: string
    Model: string
    Count: number
  }> = []
  chartTimes.forEach(({ time, modelMap }) => {
    const timeData = topTrendModels.map((model) => {
      const stats = modelMap?.get(model)
      return {
        Time: time,
        Model: model,
        Count: Number(stats?.count) || 0,
      }
    })
    if (otherTrendModels.length > 0) {
      const otherCount = otherTrendModels.reduce((sum, model) => {
        const stats = modelMap?.get(model)
        return sum + (Number(stats?.count) || 0)
      }, 0)
      timeData.push({
        Time: time,
        Model: otherLabel,
        Count: otherCount,
      })
    }
    modelLineValues.push(...timeData)
  })

  // Rank bar: model call count ranking (top 20 + "Other" bucket)
  const MAX_RANK_MODELS = 20
  const allRankValues = Array.from(modelTotalsMap.entries())
    .map(([model, stats]) => ({
      Model: model,
      Count: Number(stats.count) || 0,
    }))
    .sort((a, b) => b.Count - a.Count)

  let rankValues: typeof allRankValues
  if (allRankValues.length > MAX_RANK_MODELS) {
    const topModels = allRankValues.slice(0, MAX_RANK_MODELS)
    const otherCount = allRankValues
      .slice(MAX_RANK_MODELS)
      .reduce((sum, item) => sum + item.Count, 0)
    rankValues = [...topModels, { Model: otherLabel, Count: otherCount }]
  } else {
    rankValues = allRankValues
  }

  const modelLine = {
    type: 'line',
    dataId: 'distribution',
    xField: 'Time',
    seriesField: 'Model',
    stack: false,
  }

  return {
    spec_pie: {
      type: 'pie',
      data: [{ id: 'id0', values: pieValues }],
      outerRadius: 0.8,
      innerRadius: 0.5,
      padAngle: 0.6,
      valueField: 'value',
      categoryField: 'type',
      pie: {
        style:
          chartCornerRadius == null ? {} : { cornerRadius: chartCornerRadius },
        state: {
          hover: { outerRadius: 0.85, stroke: '#000', lineWidth: 1 },
          selected: { outerRadius: 0.85, stroke: '#000', lineWidth: 1 },
        },
      },
      title: {
        visible: true,
        text: tt('Call Count Distribution'),
      },
      legends: { visible: true, orient: 'left' },
      label: { visible: true },
      color: modelColor,
      tooltip: {
        mark: {
          content: [
            {
              key: (datum: Record<string, unknown>) => datum?.type,
              value: (datum: Record<string, unknown>) =>
                formatInt(Number(datum?.value) || 0),
            },
          ],
        },
      },
      background: { fill: 'transparent' },
      animation: true,
    },
    distribution: {
      bar: {
        type: 'bar',
        data: [{ id: 'barData', values: barValues }],
        xField: 'Time',
        yField: 'Tokens',
        seriesField: 'Model',
        stack: true,
        legends: { visible: true, selectMode: 'single' },
        color: modelColor,
        bar: { state: { hover: { stroke: '#000', lineWidth: 1 } } },
        tooltip: makeDistributionTooltip(false),
      },
      line: {
        type: 'common',
        data: [{ id: 'distribution', values: lineValues }],
        color: modelColor,
        legends: { visible: true, selectMode: 'single' },
        series: [
          {
            ...modelLine,
            id: 'tokens',
            yField: 'Tokens',
            line: { style: { lineWidth: 2 } },
            point: { visible: false },
          },
          {
            ...modelLine,
            id: 'cache',
            yField: 'CacheHitRate',
            invalidType: 'break',
            line: { style: { lineWidth: 2, lineDash: [5, 4] } },
            point: { visible: true, style: { size: 4 } },
            // Both metrics already appear in the token series' row for this model.
            tooltip: { dimension: { visible: false } },
          },
        ],
        axes: [
          { orient: 'bottom', type: 'band' },
          { orient: 'left', type: 'linear', seriesId: 'tokens', min: 0 },
          {
            orient: 'right',
            type: 'linear',
            seriesId: 'cache',
            min: 0,
            max: 100,
            grid: { visible: false },
            label: {
              formatMethod: (value: number | string) =>
                formatPercent(Number(value)),
            },
          },
        ],
        tooltip: makeDistributionTooltip(true),
      },
    },
    cacheHitRateDisplay:
      totalCacheRate === null
        ? tt('No data available')
        : formatPercent(totalCacheRate),
    spec_model_line: {
      type: 'area',
      data: [{ id: 'lineData', values: modelLineValues }],
      xField: 'Time',
      yField: 'Count',
      seriesField: 'Model',
      stack: false,
      legends: { visible: true, selectMode: 'single' },
      color: modelColor,
      title: {
        visible: true,
        text: tt('Call Trend'),
      },
      tooltip: {
        mark: {
          content: [
            {
              key: (datum: Record<string, unknown>) => datum?.Model,
              value: (datum: Record<string, unknown>) =>
                formatInt(Number(datum?.Count) || 0),
            },
          ],
        },
        dimension: {
          content: [
            {
              key: (datum: Record<string, unknown>) => datum?.Model,
              value: (datum: Record<string, unknown>) =>
                Number(datum?.Count) || 0,
            },
          ],
          updateContent: (
            array: Array<{
              key: string
              value: string | number
            }>
          ) => {
            const modelItems = array.filter(
              (item) => !isOtherTooltipKey(item.key)
            )
            const otherItems = array.filter((item) =>
              isOtherTooltipKey(item.key)
            )
            modelItems.sort(
              (a, b) => (Number(b.value) || 0) - (Number(a.value) || 0)
            )
            array = [...modelItems, ...otherItems]

            let sum = 0
            for (let i = 0; i < array.length; i++) {
              const v = Number(array[i].value) || 0
              sum += v
              array[i].value = formatInt(v)
            }
            array.unshift({
              key: tt('Total:'),
              value: formatInt(sum),
            })
            return array
          },
        },
      },
      area: {
        style: {
          fillOpacity: 0.08,
          curveType: 'monotone',
        },
      },
      line: {
        style: {
          lineWidth: 2,
          curveType: 'monotone',
        },
      },
      point: { visible: false },
      background: { fill: 'transparent' },
      animation: true,
    },
    spec_rank_bar: {
      type: 'bar',
      data: [{ id: 'rankData', values: rankValues }],
      xField: 'Model',
      yField: 'Count',
      seriesField: 'Model',
      legends: { visible: true, selectMode: 'single' },
      color: modelColor,
      title: {
        visible: true,
        text: tt('Call Count Ranking'),
      },
      bar: {
        state: {
          hover: { stroke: '#000', lineWidth: 1 },
        },
      },
      tooltip: {
        mark: {
          content: [
            {
              key: (datum: Record<string, unknown>) => datum?.Model,
              value: (datum: Record<string, unknown>) =>
                formatInt(Number(datum?.Count) || 0),
            },
          ],
        },
      },
      background: { fill: 'transparent' },
      animation: true,
    },
    totalQuotaDisplay: formatQuotaTotal(totalQuotaRaw),
    totalCountDisplay: formatInt(totalTimes),
    totalTokensDisplay: formatInt(totalTokensRaw),
  }
}

const USER_COLOR_FALLBACKS = [
  '#5B8FF9',
  '#5AD8A6',
  '#F6BD16',
  '#E8684A',
  '#6DC8EC',
  '#9270CA',
  '#FF9D4D',
  '#269A99',
  '#FF99C3',
  '#5D7092',
]

function userKey(row: Pick<QuotaDataItem, 'user_id' | 'username'>) {
  return row.user_id || row.username || 'unknown'
}

function getUserTotals(data: QuotaDataItem[]): UserConsumptionRow[] {
  const users = new Map<number | string, UserConsumptionRow>()
  for (const item of data) {
    const key = userKey(item)
    let user = users.get(key)
    if (!user) {
      user = {
        user_id: item.user_id ?? 0,
        username: item.username ?? '',
        display_name: item.display_name,
        qq_id: item.qq_id,
        quota: 0,
      }
      users.set(key, user)
    }
    user.quota += Number(item.quota) || 0
    if (!user.display_name?.trim()) user.display_name = item.display_name
  }
  return Array.from(users.values()).sort(
    (a, b) => b.quota - a.quota || a.username.localeCompare(b.username)
  )
}

function getUserSeriesNames(ranking: UserConsumptionRow[]) {
  const names = ranking.map((user) =>
    getUserDisplayName(user.display_name, user.username, user.user_id)
  )
  const counts = new Map<string, number>()
  for (const name of names) counts.set(name, (counts.get(name) ?? 0) + 1)
  const series = new Map<number | string, string>()
  ranking.forEach((user, index) => {
    const name = names[index]
    const key = userKey(user)
    series.set(key, counts.get(name) === 1 ? name : `${name} #${key}`)
  })
  return series
}

function getChartTimeBucket(timestamp: number, granularity: TimeGranularity) {
  const date = new Date(timestamp * 1000)
  if (granularity === 'hour') return startOfHour(date).getTime() / 1000
  if (granularity === 'week')
    return startOfWeek(date, { weekStartsOn: 1 }).getTime() / 1000
  return startOfDay(date).getTime() / 1000
}

export function processUserChartData(
  data: QuotaDataItem[],
  timeGranularity: TimeGranularity = 'day',
  t?: TFunction,
  limit: number | 'all' = 10,
  themeKey?: string,
  selectedUserId?: number
): ProcessedUserChartData {
  const tt: TFunction = t ?? ((x) => x)
  const themeUserColors = getThemeChartColors(themeKey)
  const userColorRange = themeUserColors.length
    ? themeUserColors
    : USER_COLOR_FALLBACKS
  const formatVal = (raw: number) => renderQuotaCompat(raw, 2)
  const users = getUserTotals(data)
  const eligible = users.filter(
    (user) =>
      user.quota > 0 &&
      (selectedUserId === undefined || user.user_id === selectedUserId)
  )
  const ranking = limit === 'all' ? eligible : eligible.slice(0, limit)
  const totalQuota = ranking.reduce((sum, user) => sum + user.quota, 0)
  const series = getUserSeriesNames(ranking)
  const buckets = new Map<number, Map<string, number>>()
  for (const item of data) {
    const name = series.get(userKey(item))
    if (!name) continue
    const time = getChartTimeBucket(item.created_at, timeGranularity)
    const bucket = buckets.get(time) ?? new Map<string, number>()
    bucket.set(name, (bucket.get(name) ?? 0) + (Number(item.quota) || 0))
    buckets.set(time, bucket)
  }

  const times = Array.from(buckets.keys()).sort((a, b) => a - b)
  const showYear =
    times.length > 1 &&
    new Date(times[0] * 1000).getFullYear() !==
      new Date(times[times.length - 1] * 1000).getFullYear()
  const trendValues: { Time: string; User: string; rawQuota: number }[] = []
  times.forEach((time, index) => {
    const year = showYear ? `${new Date(time * 1000).getFullYear()}-` : ''
    const label = year + formatChartTime(time, timeGranularity)
    const bucket = buckets.get(time)!
    // Bound zero filling for an unbounded ranking to the edges of inactive spans.
    const names =
      series.size > 50
        ? new Set([
            ...(buckets.get(times[index - 1])?.keys() ?? []),
            ...bucket.keys(),
            ...(buckets.get(times[index + 1])?.keys() ?? []),
          ])
        : series.values()
    for (const name of names) {
      trendValues.push({
        Time: label,
        User: name,
        rawQuota: bucket.get(name) ?? 0,
      })
    }
  })

  return {
    users,
    ranking,
    spec_user_trend: {
      type: 'area',
      data: [{ id: 'userTrendData', values: trendValues }],
      xField: 'Time',
      yField: 'rawQuota',
      seriesField: 'User',
      stack: false,
      title: {
        visible: true,
        subtext: ranking.length
          ? `${tt('Total:')} ${formatVal(totalQuota)}`
          : tt('No data available'),
      },
      legends: { visible: true, selectMode: 'single' },
      axes: [
        { orient: 'bottom', type: 'band' },
        {
          orient: 'left',
          type: 'linear',
          label: {
            formatMethod: (value: number) => formatVal(value),
          },
        },
      ],
      tooltip: {
        mark: {
          content: [
            {
              key: (datum: Record<string, unknown>) => datum?.User,
              value: (datum: Record<string, unknown>) =>
                formatVal(Number(datum?.rawQuota) || 0),
            },
          ],
        },
        dimension: {
          content: [
            {
              key: (datum: Record<string, unknown>) => datum?.User,
              value: (datum: Record<string, unknown>) =>
                Number(datum?.rawQuota) || 0,
            },
          ],
          updateContent: (
            array: Array<{
              key: string
              value: string | number
            }>
          ) => {
            array.sort(
              (a, b) => (Number(b.value) || 0) - (Number(a.value) || 0)
            )
            let sum = 0
            for (let i = 0; i < array.length; i++) {
              const v = Number(array[i].value) || 0
              sum += v
              array[i].value = formatVal(v)
            }
            array.unshift({
              key: tt('Total:'),
              value: formatVal(sum),
            })
            return array
          },
        },
      },
      area: {
        style: {
          fillOpacity: 0.15,
          curveType: 'monotone',
        },
      },
      line: {
        style: {
          lineWidth: 2,
          curveType: 'monotone',
        },
      },
      point: { visible: times.length === 1 },
      color: { type: 'ordinal', range: userColorRange },
      background: { fill: 'transparent' },
      animation: true,
    },
  }
}
