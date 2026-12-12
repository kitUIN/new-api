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
import zh from '@/i18n/locales/zh.json'
import { createInstance } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { buildRelayTiming } from './relay-timing'

const i18n = createInstance()
void i18n.init({ lng: 'zh', resources: { zh }, initAsync: false })
const t = i18n.t.bind(i18n)
const request = {
  relay_timing_version: 2,
  request_start_at: '2026-12-12T12:34:56.000Z',
  pre_upstream_ms: 2404,
  upstream_first_byte_ms: 326,
  first_response_ms: 2734,
  upstream_total_ms: 2250,
  total_ms: 4674,
}

test('splits legacy queue time out of preparation without fabricating timestamps', () => {
  const timing = buildRelayTiming({ ...request, concurrency_queue_ms: 2380 }, t)
  assert.ok(timing)
  assert.equal(timing.durationOnly, true)
  assert.equal(timing.timelineEnd, 4674)
  assert.deepEqual(
    timing.segments.map((stage) => stage.elapsed),
    [24, 2380, 326, 4, 1920, 20]
  )
  assert.deepEqual(timing.segments[1].spans, [{ start: 24, elapsed: 2380 }])
  assert.deepEqual(timing.timestamps[1], {
    label: '并发排队时间',
    value: '2380ms',
  })
  assert.equal(timing.timestamps[2].label, '开始请求上游')
})

test('shows each real wait and keeps one queue total across retries', () => {
  const timing = buildRelayTiming(
    {
      ...request,
      concurrency_queue_ms: 2000,
      concurrency_queue_intervals: [
        {
          start_at: '2026-12-12T12:34:56.020456Z',
          end_at: '2026-12-12T12:34:56.520456Z',
        },
        {
          start_at: '2026-12-12T12:34:56.600Z',
          end_at: '2026-12-12T12:34:58.100Z',
        },
      ],
    },
    t
  )
  assert.ok(timing)
  assert.equal(timing.durationOnly, false)
  assert.equal(timing.segments[0].elapsed, 404)
  assert.deepEqual(timing.segments[0].spans, [
    { start: 0, elapsed: 20 },
    { start: 520, elapsed: 80 },
    { start: 2100, elapsed: 304 },
  ])
  assert.deepEqual(timing.segments[1].spans, [
    { start: 20, elapsed: 500 },
    { start: 600, elapsed: 1500 },
  ])
  assert.equal(timing.timestamps[1].label, '开始并发排队 #1')
  assert.match(timing.timestamps[1].value, /56[.]020$/)
  assert.equal(timing.timestamps[4].label, '结束并发排队 #2')
  assert.match(timing.timestamps[4].value, /58[.]100$/)
  assert.equal(timing.timestamps[5].label, '开始请求上游')
  assert.equal(timing.timestamps[7].label, '返回给用户首字')
})

test('handles a live queue without a dispatch or end timestamp', () => {
  const timing = buildRelayTiming(
    {
      concurrency_queue_ms: 350,
      concurrency_queue_intervals: [{ start_at: request.request_start_at }],
    },
    t
  )
  assert.ok(timing)
  assert.equal(timing.segments.length, 1)
  assert.equal(timing.timelineEnd, 350)
  assert.equal(timing.timestamps[1].value, '—')
})

test('does not add a wait to unqueued logs or negative spans to inconsistent data', () => {
  assert.equal(buildRelayTiming({}, t), null)
  const timing = buildRelayTiming(request, t)
  assert.equal(timing?.segments.length, 5)
  assert.equal(timing?.segments[0].elapsed, 2404)
  const invalid = buildRelayTiming(
    { ...request, concurrency_queue_ms: 2500 },
    t
  )
  assert.equal(invalid?.segments[0].elapsed, null)
  assert.deepEqual(invalid?.segments[1].spans, [{ start: 0, elapsed: 2404 }])
})
