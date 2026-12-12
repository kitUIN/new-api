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
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'
import type { QuotaDataItem } from '../types'
import { processUserChartData } from './charts'
import { getStatsTimeRange, toUnixTimeRange } from './filters'

describe('dashboard stats periods', () => {
  const now = new Date(2026, 0, 4, 13, 45, 31) // Sunday

  test('uses local dates, Monday weeks and inclusive end timestamps', () => {
    const ranges = [
      ['all', new Date(0), now],
      ['today', new Date(2026, 0, 4), now],
      ['yesterday', new Date(2026, 0, 3), new Date(2026, 0, 3, 23, 59, 59)],
      ['week', new Date(2025, 11, 29), now],
      ['last_week', new Date(2025, 11, 22), new Date(2025, 11, 28, 23, 59, 59)],
      ['month', new Date(2026, 0, 1), now],
      ['last_month', new Date(2025, 11, 1), new Date(2025, 11, 31, 23, 59, 59)],
    ] as const
    for (const [period, start, end] of ranges) {
      assert.deepEqual(
        getStatsTimeRange(period, now),
        toUnixTimeRange({ start, end }),
        period
      )
    }
  })

  test('includes leap day in the previous calendar month', () => {
    assert.deepEqual(
      getStatsTimeRange('last_month', new Date(2024, 2, 31)),
      toUnixTimeRange({
        start: new Date(2024, 1, 1),
        end: new Date(2024, 1, 29, 23, 59, 59),
      })
    )
  })
})

describe('user consumption', () => {
  const created_at = new Date(2026, 0, 1, 15).getTime() / 1000
  const users: QuotaDataItem[] = Array.from({ length: 52 }, (_, index) => ({
    user_id: index + 1,
    username: `account${index + 1}`,
    display_name: `Name ${index + 1}`,
    quota: index,
    created_at,
  }))

  test('all includes every user with a positive total in both views', () => {
    const data = [
      ...users,
      { ...users[1], quota: -1 },
      { ...users[0], quota: 8 },
    ]
    const result = processUserChartData(data, 'day', undefined, 'all')
    assert.equal(result.ranking.length, 51)
    assert.equal(result.ranking[0].user_id, 52)
    assert.ok(result.ranking.every((user) => user.user_id !== 2))
    const points = result.spec_user_trend.data[0].values as { User: string }[]
    assert.equal(points.length, 51)
    assert.ok(points.some((point) => point.User === 'Name 1'))
    assert.ok(points.every((point) => point.User !== 'Name 2'))
  })

  test('applies the user filter before the ranking limit', () => {
    const top = processUserChartData(users, 'hour', undefined, 5)
    assert.deepEqual(
      top.ranking.map((user) => user.user_id),
      [52, 51, 50, 49, 48]
    )
    const selected = processUserChartData(
      users,
      'hour',
      undefined,
      5,
      undefined,
      3
    )
    assert.deepEqual(
      selected.ranking.map((user) => user.user_id),
      [3]
    )
    assert.equal(selected.spec_user_trend.data[0].values[0].User, 'Name 3')
    const empty = processUserChartData(
      users,
      'day',
      undefined,
      'all',
      undefined,
      100
    )
    assert.deepEqual(empty.ranking, [])
    assert.deepEqual(empty.spec_user_trend.data[0].values, [])
  })

  test('groups by ID and keeps duplicate nicknames distinct in the trend', () => {
    const data = [
      { ...users[1], username: 'old', display_name: ' Sky ', quota: 3 },
      { ...users[1], username: 'new', display_name: 'Sky', quota: 5 },
      { ...users[2], display_name: 'Sky', quota: 4 },
      { ...users[3], display_name: ' ', quota: 2 },
    ]
    const result = processUserChartData(data)
    assert.deepEqual(result.spec_user_trend.data[0].values, [
      { Time: '01-01', User: 'Sky #2', rawQuota: 8 },
      { Time: '01-01', User: 'Sky #3', rawQuota: 4 },
      { Time: '01-01', User: 'account4', rawQuota: 2 },
    ])
  })

  test('buckets by calendar week and keeps years in chronological order', () => {
    const data = [
      new Date(2026, 0, 5),
      new Date(2026, 0, 4),
      new Date(2025, 11, 29),
    ].map((date) => ({
      ...users[2],
      created_at: date.getTime() / 1000,
    }))
    const result = processUserChartData(data, 'week')
    assert.deepEqual(result.spec_user_trend.data[0].values, [
      { Time: '2025-12-29 - 01-04', User: 'Name 3', rawQuota: 4 },
      { Time: '2026-01-05 - 01-11', User: 'Name 3', rawQuota: 2 },
    ])
  })
})
