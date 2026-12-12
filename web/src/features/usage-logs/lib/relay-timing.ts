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
import type { TFunction } from 'i18next'
import dayjs from '@/lib/dayjs'
import type { LogOtherData } from '../types'

function duration(value: unknown): number | null {
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 0)
    return null
  return value
}

function timestamp(value: string): string {
  const normalized = value.replace(/\.(\d{3})\d*(Z|[+-]\d{2}:\d{2})$/, '.$1$2')
  const parsed = dayjs(normalized)
  return parsed.isValid() ? parsed.format('YYYY-MM-DD HH:mm:ss.SSS') : value
}

function addDuration(start: number | null, elapsed: unknown): number | null {
  const value = duration(elapsed)
  return start !== null && value !== null ? start + value : null
}

type Span = { start: number; elapsed: number }

type Stage = {
  label: string
  elapsed: number | null
  color: string
  spans: Span[]
}

// Queueing is part of pre_upstream_ms. A retry can split preparation into
// several spans, but the legend should report just one total per stage.
function splitPreparation(
  upstream: number | null,
  queueMs: number,
  intervals: NonNullable<LogOtherData['concurrency_queue_intervals']>,
  requestStart?: string
) {
  const preparation: Span[] = []
  const queue: Span[] = []
  let cursor = 0
  let remaining = Math.min(queueMs, upstream ?? queueMs)
  const origin = dayjs(requestStart ?? intervals[0]?.start_at ?? '')
  for (const [index, interval] of intervals.entries()) {
    const start = dayjs(interval.start_at)
    const offset = start.diff(origin)
    if (!Number.isFinite(offset) || !remaining) continue
    // Absolute timestamps and accumulated durations round independently.
    // Reserve room for all remaining waits, including the last fraction.
    const at = Math.max(
      cursor,
      Math.min(offset, (upstream ?? Infinity) - remaining)
    )
    const measured =
      interval.end_at && duration(dayjs(interval.end_at).diff(start))
    const elapsed =
      index === intervals.length - 1
        ? remaining
        : Math.min(measured || 0, remaining)
    if (upstream !== null && at > cursor)
      preparation.push({ start: cursor, elapsed: at - cursor })
    if (elapsed > 0) queue.push({ start: at, elapsed })
    cursor = at + elapsed
    remaining -= elapsed
  }
  // Duration-only logs have no precise start/end. Place their wait just
  // before dispatch for visualization only, never as measured timestamps.
  const tail = upstream === null ? cursor : upstream - remaining
  if (tail > cursor) preparation.push({ start: cursor, elapsed: tail - cursor })
  if (remaining > 0) queue.push({ start: tail, elapsed: remaining })
  return { preparation, queue }
}

export function buildRelayTiming(other: LogOtherData, t: TFunction) {
  const queueMs = duration(other.concurrency_queue_ms)
  const intervals = Array.isArray(other.concurrency_queue_intervals)
    ? other.concurrency_queue_intervals.filter((item) => item?.start_at)
    : []

  // Prefer measured durations; timestamps also support older logs.
  function offset(value: number | null, at?: string): number | null {
    if (value !== null) return value
    if (!at || !other.request_start_at) return null
    return duration(dayjs(at).diff(dayjs(other.request_start_at)))
  }

  const upstreamOffset = offset(
    duration(other.pre_upstream_ms) ??
      addDuration(
        duration(other.request_body_receive_ms),
        other.upstream_prepare_ms
      ),
    other.upstream_request_start_at
  )
  const legacyTiming = (other.relay_timing_version ?? 1) < 2
  const events = [
    { label: t('收到请求'), value: 0, at: other.request_start_at },
    {
      label: t('开始请求上游'),
      value: upstreamOffset,
      at: other.upstream_request_start_at,
    },
    {
      label: t('上游返回首字'),
      value: offset(
        addDuration(upstreamOffset, other.upstream_first_byte_ms),
        other.upstream_first_byte_at
      ),
      at: other.upstream_first_byte_at,
    },
    {
      label: t('上游结束返回'),
      value: legacyTiming
        ? null
        : offset(
            addDuration(upstreamOffset, other.upstream_total_ms),
            other.upstream_request_end_at
          ),
      at: legacyTiming ? undefined : other.upstream_request_end_at,
    },
    {
      label: t('返回给用户首字'),
      value:
        duration(other.first_response_ms) ??
        addDuration(upstreamOffset, other.upstream_to_first_response_ms),
    },
    { label: t('请求结束'), value: duration(other.total_ms) },
  ]
  // SSE forwards data while the upstream is still streaming. The downstream
  // first response therefore usually precedes the upstream's final byte.
  if (
    events[3].value !== null &&
    events[4].value !== null &&
    events[4].value < events[3].value
  ) {
    ;[events[3], events[4]] = [events[4], events[3]]
  }
  const hasTimeline = Boolean(
    other.request_start_at ||
    events.slice(1).some((event) => event.value !== null || event.at)
  )
  if (!hasTimeline && queueMs === null && !intervals.length) return null

  const requestStart = dayjs(other.request_start_at ?? '')
  const timestamps = (hasTimeline ? events : []).map((event) => {
    let value = event.at
    if (!value && event.value !== null && requestStart.isValid()) {
      value = requestStart.add(event.value, 'millisecond').toISOString()
    }
    return { label: event.label, value: value ? timestamp(value) : '—' }
  })
  const queueRows = intervals.flatMap((interval, index) => {
    const suffix = intervals.length > 1 ? ` #${index + 1}` : ''
    return [
      {
        label: t('usageLogs.queueStart') + suffix,
        value: timestamp(interval.start_at),
      },
      {
        label: t('usageLogs.queueEnd') + suffix,
        value: interval.end_at ? timestamp(interval.end_at) : '—',
      },
    ]
  })
  const queueLabel = t('usageLogs.concurrencyQueueTime')
  if (queueMs !== null && !queueRows.length) {
    queueRows.push({ label: queueLabel, value: `${queueMs}ms` })
  }
  timestamps.splice(1, 0, ...queueRows)

  const { preparation, queue } = splitPreparation(
    upstreamOffset,
    queueMs ?? 0,
    intervals,
    other.request_start_at
  )
  const timelineEnd = Math.max(
    ...events.map((event) => event.value ?? 0),
    ...queue.map((span) => span.start + span.elapsed)
  )
  const stages: Stage[] = []
  if (hasTimeline) {
    stages.push({
      label: t('请求上游前准备'),
      color: 'var(--chart-1)',
      elapsed:
        upstreamOffset === null
          ? null
          : duration(upstreamOffset - (queueMs ?? 0)),
      spans: preparation,
    })
  }
  if (queueMs !== null || intervals.length) {
    stages.push({
      label: queueLabel,
      elapsed: queueMs,
      color: 'var(--warning)',
      spans: queue,
    })
  }
  if (hasTimeline) {
    events.slice(2).forEach((event, index) => {
      const start = events[index + 1]
      // Missing or reversed intervals are unknown, not zero-duration stages.
      const elapsed =
        start.value !== null && event.value !== null
          ? duration(event.value - start.value)
          : null
      stages.push({
        label: `${start.label} → ${event.label}`,
        color: `var(--chart-${index + 2})`,
        elapsed,
        spans:
          elapsed && start.value !== null
            ? [{ start: start.value, elapsed }]
            : [],
      })
    })
  }
  const segments = stages.map((stage) => ({
    ...stage,
    sharePercent:
      stage.elapsed !== null && timelineEnd > 0 && stage.elapsed <= timelineEnd
        ? Math.round((stage.elapsed / timelineEnd) * 100)
        : null,
    display: stage.elapsed === null ? '—' : `${stage.elapsed}ms`,
  }))
  return {
    segments,
    timestamps,
    timelineEnd,
    legacyTiming: legacyTiming && hasTimeline,
    durationOnly: queueMs !== null && queueMs > 0 && !intervals.length,
  }
}
