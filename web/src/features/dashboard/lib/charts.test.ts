import assert from 'node:assert/strict'
import { describe, test } from 'node:test'
import { formatPercent } from '@/lib/format'
import type { QuotaDataItem } from '../types'
import { processChartData } from './charts'
import { getSavedChartPreferences } from './filters'

function getTooltipLabel(entry: {
  key: string | ((datum: Record<string, unknown>) => string)
}) {
  return typeof entry.key === 'function' ? entry.key({}) : entry.key
}

function getTooltipValue(
  entry: {
    value:
      | string
      | number
      | ((datum: Record<string, unknown>) => string | number)
  },
  datum: Record<string, unknown>
) {
  return typeof entry.value === 'function' ? entry.value(datum) : entry.value
}

describe('processChartData', () => {
  const monday = new Date(2026, 11, 14, 12).getTime() / 1000

  test('defaults to the combined line chart', () => {
    assert.equal(
      getSavedChartPreferences().consumptionDistributionChart,
      'line'
    )
  })

  test('shows weighted cache hits alongside token totals for each model', () => {
    const first = { created_at: monday, model_name: 'alpha' }
    const charts = processChartData([
      { ...first, prompt_tokens: 10, cache_read_tokens: 10 },
      {
        ...first,
        prompt_tokens: 90,
        cache_read_tokens: 15,
        cache_write_tokens: 50,
        completion_tokens: 20,
      },
      {
        ...first,
        model_name: 'beta',
        prompt_tokens: 150,
        cache_read_tokens: 0,
      },
    ])

    assert.ok(charts.distribution)
    const { line, bar } = charts.distribution
    assert.equal(line.type, 'common')
    assert.equal(line.data.length, 1)
    assert.equal(line.series.length, 2)
    const [tokens, cache] = line.series
    for (const series of line.series) {
      assert.equal(series.type, 'line')
      assert.equal(series.dataId, line.data[0].id)
      assert.equal(series.xField, 'Time')
      assert.equal(series.seriesField, 'Model')
      assert.equal(series.stack, false)
    }
    assert.equal(tokens.yField, 'Tokens')
    assert.equal(cache.yField, 'CacheHitRate')
    assert.equal(cache.invalidType, 'break')
    assert.equal(line.axes[1].seriesId, tokens.id)
    const right = line.axes[2]
    assert.equal(right.orient, 'right')
    assert.equal(right.seriesId, cache.id)
    assert.equal(right.min, 0)
    assert.equal(right.max, 100)
    assert.equal(right.label.formatMethod(100), formatPercent(100))
    assert.equal(charts.cacheHitRateDisplay, formatPercent(10))

    const points = line.data[0].values as {
      Model: string
      Tokens: number
      CacheHitRate: number | null
    }[]
    const alpha = points.find(
      (p) => p.Model === 'alpha' && p.CacheHitRate !== null
    )
    assert.equal(alpha?.CacheHitRate, 25)
    assert.ok(points.some((p) => p.Model === 'beta' && p.CacheHitRate === 0))
    const tooltip = line.tooltip.dimension.updateContent(
      points.slice(-2).map((datum) => ({
        key: datum.Model,
        value: datum.Tokens,
        datum,
      }))
    )
    assert.deepEqual(
      tooltip.map((item: { value: string }) => item.value),
      ['320', `170 · ${formatPercent(25)}`, `150 · ${formatPercent(0)}`]
    )

    assert.equal(bar.type, 'bar')
    assert.equal(bar.yField, 'Tokens')
    assert.equal(bar.series, undefined)
    assert.ok(!('CacheHitRate' in bar.data[0].values.at(-1)))
  })

  test('keeps sparse hourly buckets and aggregates the same calendar week', () => {
    const rows = [
      { created_at: monday, prompt_tokens: 90, cache_read_tokens: 45 },
      { created_at: monday + 86400, prompt_tokens: 10, cache_read_tokens: 0 },
    ]
    const hourly = processChartData(rows, 'hour')
    const points = hourly.distribution!.line.data[0].values as {
      CacheHitRate: number | null
    }[]
    assert.deepEqual(
      points.map((p) => p.CacheHitRate).filter((v) => v !== null),
      [50, 0]
    )
    const weekly = processChartData(rows, 'week')
    const week = weekly.distribution!.line.data[0].values.at(-1)
    assert.equal(week.Time, '12-14 - 12-20')
    assert.equal(week.CacheHitRate, 45)
    assert.equal(week.Tokens, 100)
  })

  test('calculates the Other series after combining model input and cache reads', () => {
    const top = Array.from({ length: 15 }, (_, i) => ({
      model_name: `top-${i}`,
      created_at: monday,
      prompt_tokens: 1000,
    }))
    const charts = processChartData([
      ...top,
      {
        model_name: 'a',
        created_at: monday,
        prompt_tokens: 10,
        cache_read_tokens: 10,
      },
      {
        model_name: 'b',
        created_at: monday,
        prompt_tokens: 90,
        cache_read_tokens: 0,
      },
    ])
    const other = charts.distribution!.line.data[0].values.find(
      (p: { Model: string; PromptTokens: number }) =>
        p.Model === 'Other' && p.PromptTokens > 0
    )
    assert.equal(other.CacheHitRate, 10)
  })

  test('distinguishes missing input from a measured zero hit rate', () => {
    const empty = processChartData([])
    assert.equal(empty.distribution, null)
    assert.equal(empty.cacheHitRateDisplay, 'No data available')
    const noInput = processChartData([{ created_at: monday, prompt_tokens: 0 }])
    assert.equal(noInput.cacheHitRateDisplay, 'No data available')
    const points = noInput.distribution!.line.data[0].values as {
      CacheHitRate: number | null
    }[]
    assert.ok(points.every((p) => p.CacheHitRate === null))
  })

  test('shows model-first tooltip rows with cache write separated from output', () => {
    const data: QuotaDataItem[] = [
      {
        created_at: 1710000000,
        model_name: 'gpt-4o',
        quota: 123,
        count: 1,
        token_used: 190,
        prompt_tokens: 100,
        completion_tokens: 40,
        cache_read_tokens: 20,
        cache_write_tokens: 30,
      },
    ]

    const chartData = processChartData(data)
    const tooltip = chartData.distribution!.bar.tooltip.mark.content as Array<{
      key: string | ((datum: Record<string, unknown>) => string)
      value:
        | string
        | number
        | ((datum: Record<string, unknown>) => string | number)
    }>
    const labels = tooltip.map(getTooltipLabel)

    assert.deepEqual(labels, [
      'Model',
      'Total tokens',
      'Total input',
      'Cache Read',
      'Cache Write',
      'Output Tokens',
      'Total cost',
    ])

    const datum = {
      Tokens: 190,
      PromptTokens: 100,
      CacheReadTokens: 20,
      CompletionTokens: 40,
      CacheWriteTokens: 30,
      rawQuota: 123,
    }

    assert.equal(
      getTooltipValue(tooltip[0], { ...datum, Model: 'gpt-4o' }),
      'gpt-4o'
    )
    assert.equal(getTooltipValue(tooltip[4], datum), '30')
    assert.equal(getTooltipValue(tooltip[5], datum), '40')
  })
})
