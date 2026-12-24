import assert from 'node:assert/strict'
import { describe, test } from 'node:test'
import { formatPercent } from '@/lib/format'
import type { QuotaDataItem } from '../types'
import { processChartData } from './charts'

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

    assert.deepEqual(charts.spec_cache_bar.xField, ['Time', 'Model'])
    for (const [cache, tokens] of [
      [charts.spec_cache_bar, charts.spec_line],
      [charts.spec_cache_area, charts.spec_area],
    ]) {
      assert.equal(cache.type, tokens.type)
      assert.equal(cache.stack, false)
      assert.deepEqual(cache.color, tokens.color)
      assert.equal(
        cache.title.subtext,
        `usageLogs.cacheHitRate: ${formatPercent(10)}`
      )
      const points = cache.data[0].values as {
        Model: string
        CacheHitRate: number | null
      }[]
      const alpha = points.find(
        (p) => p.Model === 'alpha' && p.CacheHitRate !== null
      )
      assert.equal(alpha?.CacheHitRate, 25)
      assert.ok(points.some((p) => p.Model === 'beta' && p.CacheHitRate === 0))
      assert.equal(
        cache.tooltip.dimension.content[0].value(alpha),
        formatPercent(25)
      )
      assert.equal(cache.axes[1].label.formatMethod(100), formatPercent(100))
    }
  })

  test('keeps sparse hourly buckets and aggregates the same calendar week', () => {
    const rows = [
      { created_at: monday, prompt_tokens: 90, cache_read_tokens: 45 },
      { created_at: monday + 86400, prompt_tokens: 10, cache_read_tokens: 0 },
    ]
    const hourly = processChartData(rows, 'hour')
    const points = hourly.spec_cache_bar.data[0].values as {
      CacheHitRate: number | null
    }[]
    assert.deepEqual(
      points.map((p) => p.CacheHitRate).filter((v) => v !== null),
      [50, 0]
    )
    const weekly = processChartData(rows, 'week')
    const week = weekly.spec_cache_area.data[0].values.at(-1)
    assert.equal(week.Time, '12-14 - 12-20')
    assert.equal(week.CacheHitRate, 45)
    assert.equal(weekly.spec_area.data[0].values.at(-1).Tokens, 100)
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
    const other = charts.spec_cache_area.data[0].values.find(
      (p: { Model: string; PromptTokens: number }) =>
        p.Model === 'Other' && p.PromptTokens > 0
    )
    assert.equal(other.CacheHitRate, 10)
  })

  test('distinguishes missing input from a measured zero hit rate', () => {
    const empty = processChartData([])
    assert.deepEqual(empty.spec_cache_bar.data[0].values, [])
    assert.equal(empty.spec_cache_area.title.subtext, 'No data available')
    const noInput = processChartData([{ created_at: monday, prompt_tokens: 0 }])
    for (const spec of [noInput.spec_cache_bar, noInput.spec_cache_area]) {
      const points = spec.data[0].values as { CacheHitRate: number | null }[]
      assert.ok(points.every((p) => p.CacheHitRate === null))
    }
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
    const tooltip = chartData.spec_line.tooltip.mark.content as Array<{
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
