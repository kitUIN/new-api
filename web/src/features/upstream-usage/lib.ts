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
import type { UsageAccount, UsageWindow } from './types'

export type UsageProjection = {
  remaining: number
  at: number
}

export function projectWindowUsage(sample: {
  used: number | null | undefined
  durationSeconds: number | undefined
  resetAt: number | null
  remainingSeconds?: number
  updatedAt: number | null
  now: number
}): UsageProjection | null {
  const { used, resetAt, now, durationSeconds } = sample
  if (
    (durationSeconds !== 5 * 3600 && durationSeconds !== 7 * 86400) ||
    used == null ||
    !Number.isFinite(used) ||
    used <= 0 ||
    used >= 100 ||
    resetAt == null ||
    !Number.isFinite(resetAt) ||
    resetAt <= now ||
    resetAt - now > durationSeconds * 1000
  )
    return null

  // OAuth windows can be sampled independently. Prefer the countdown captured
  // with this utilization so a clock tick alone doesn't change the average.
  const duration = durationSeconds * 1000
  const sampledAt =
    sample.remainingSeconds && sample.remainingSeconds > 0
      ? resetAt - sample.remainingSeconds * 1000
      : (sample.updatedAt ?? now)
  const elapsed = duration - (resetAt - sampledAt)
  if (elapsed <= 0 || sampledAt > now) return null

  const projectedUsed = (used * duration) / elapsed
  if (projectedUsed < 100)
    return { remaining: 100 - projectedUsed, at: resetAt }

  const exhaustedAt = sampledAt + ((100 - used) * elapsed) / used
  return exhaustedAt > now ? { remaining: 0, at: exhaustedAt } : null
}

// Estimate the full window's capacity from the upstream's reported usage ratio.
export function estimateUsageCapacity(
  window: UsageWindow,
  usedCost = window.window_stats?.cost
): {
  cost: number
  tokens: number
} | null {
  const stats = window.window_stats
  if (
    !stats ||
    window.utilization == null ||
    !Number.isFinite(window.utilization) ||
    window.utilization <= 0 ||
    window.utilization > 100 ||
    usedCost == null ||
    !Number.isFinite(usedCost) ||
    !Number.isFinite(stats.tokens) ||
    usedCost < 0 ||
    stats.tokens < 0
  )
    return null
  const cost = (usedCost / window.utilization) * 100
  const tokens = (stats.tokens / window.utilization) * 100
  return Number.isFinite(cost) && Number.isFinite(tokens)
    ? { cost, tokens }
    : null
}

export function remainingUsage(
  accounts: Pick<UsageAccount, 'available' | 'usage'>[],
  window: 'five_hour' | 'seven_day'
): number | null {
  if (!accounts.length) return null
  let totalSpent = 0
  let totalCapacity = 0
  let remainingSum = 0
  let hasAllEstimates = true
  for (const account of accounts) {
    const usage = account.usage?.[window]
    if (
      !account.available ||
      usage?.utilization == null ||
      !Number.isFinite(usage.utilization)
    )
      return null

    const remaining = 100 - Math.min(100, Math.max(0, usage.utilization))
    if (accounts.length === 1) return remaining
    remainingSum += remaining

    const estimate = estimateUsageCapacity(usage)
    if (!usage.window_stats || !estimate || estimate.cost <= 0) {
      hasAllEstimates = false
      continue
    }
    totalSpent += usage.window_stats.cost
    totalCapacity += estimate.cost
  }

  // Preserve an exact zero for the reset countdown despite rounding in estimates.
  if (remainingSum === 0) return 0
  // Never drop an account (e.g. a fresh window at 0% used) from the group.
  if (!hasAllEstimates || !Number.isFinite(totalCapacity))
    return remainingSum / accounts.length
  return Math.max(0, 100 - (totalSpent / totalCapacity) * 100)
}

// The two OAuth windows can be observed separately. Once a window resets,
// its last utilization no longer describes the new window.
export function localAccountUsage(
  usage: UsageAccount['usage'] | undefined,
  now: number,
  totals?: UsageAccount['usage']
): UsageAccount['usage'] {
  if (!usage) return null
  const current = (kind: 'five_hour' | 'seven_day') => {
    const window = usage[kind]
    if (!window) return null
    if (window.utilization_unknown || Date.parse(window.resets_at) <= now)
      return { ...window, utilization: null }
    // A reset can occur between the inventory and the slower log query.
    // Legacy 5h snapshots use their reset timestamp as the window ID.
    const result = totals?.[kind]
    if (!result?.window_stats) return window
    const id = (w: UsageWindow) =>
      w.window_id || (kind === 'five_hour' ? w.resets_at : undefined)
    if (!id(window) || id(window) !== id(result)) return window
    return { ...window, window_stats: result.window_stats }
  }
  return {
    ...usage,
    five_hour: current('five_hour'),
    seven_day: current('seven_day'),
  }
}

export function usageColor(remaining: number | null): string {
  if (remaining === null) return 'text-muted-foreground'
  if (remaining < 10) return 'text-red-400/80 dark:text-red-300/70'
  if (remaining <= 30) return 'text-yellow-500/70 dark:text-yellow-200/70'
  return 'text-green-500/65 dark:text-green-300/70'
}

export function nextUsageReset(accounts: UsageAccount[]): number | null {
  if (!accounts.length) return null
  const resets = accounts.map((account) =>
    Date.parse(account.usage?.seven_day?.resets_at ?? '')
  )
  if (resets.some((reset) => !Number.isFinite(reset))) return null
  return Math.min(...resets)
}

export function formatResetCountdown(resetAt: number, now: number): string {
  const minutes = Math.max(0, Math.ceil((resetAt - now) / 60000))
  const hours = Math.floor(minutes / 60)
  if (hours >= 24) return `${Math.floor(hours / 24)}d ${hours % 24}h`
  return `${hours}h ${minutes % 60}m`
}

export type UsageTone = {
  text: string
  bar: string
  pill: string
}

export function usageTone(remaining: number | null): UsageTone {
  if (remaining === null) {
    return {
      text: 'text-muted-foreground',
      bar: 'bg-muted-foreground/40',
      pill: 'bg-muted text-muted-foreground',
    }
  }
  if (remaining < 10) {
    return {
      text: 'text-rose-600 dark:text-rose-400',
      bar: 'bg-rose-500 dark:bg-rose-400',
      pill: 'bg-rose-500/10 text-rose-700 dark:bg-rose-400/15 dark:text-rose-300',
    }
  }
  if (remaining <= 30) {
    return {
      text: 'text-amber-700 dark:text-amber-400',
      bar: 'bg-amber-500 dark:bg-amber-400',
      pill: 'bg-amber-500/12 text-amber-800 dark:bg-amber-400/15 dark:text-amber-300',
    }
  }
  return {
    text: 'text-emerald-700 dark:text-emerald-400',
    bar: 'bg-emerald-500 dark:bg-emerald-400',
    pill: 'bg-emerald-500/10 text-emerald-700 dark:bg-emerald-400/15 dark:text-emerald-300',
  }
}

export function maskEmail(email: string | null | undefined): string | null {
  const trimmed = email?.trim()
  if (!trimmed) return null
  if (trimmed.includes('*')) return trimmed
  const at = trimmed.indexOf('@')
  if (at <= 0 || at === trimmed.length - 1) {
    if (trimmed.length <= 2) return `${trimmed[0]}***`
    return `${trimmed.slice(0, 2)}***`
  }
  const local = trimmed.slice(0, at)
  const domain = trimmed.slice(at + 1)
  const visible = local.length <= 2 ? local.slice(0, 1) : local.slice(0, 2)
  return `${visible}***@${domain}`
}

export type SubscriptionTierTone =
  | 'platinum'
  | 'gold'
  | 'sapphire'
  | 'emerald'
  | 'indigo'
  | 'neutral'

export type ParsedSubscriptionTier = {
  label: string
  tone: SubscriptionTierTone
  premium: boolean
}

export function parseSubscriptionTier(
  tier: string | null | undefined
): ParsedSubscriptionTier | null {
  const trimmed = tier?.trim()
  if (!trimmed) return null
  // Some upstream inventories return plan_type aliases instead of numeric tiers.
  let normalized = trimmed.toLowerCase().replace(/[\s_-]+/g, '')
  if (normalized === 'prolite') normalized = 'pro100'
  else if (normalized === 'pro') normalized = 'pro200'

  const proMatch = normalized.match(/^pro(\d+)$/)
  if (proMatch) {
    const amount = Number(proMatch[1])
    let tone: SubscriptionTierTone = 'sapphire'
    if (amount >= 500) tone = 'platinum'
    else if (amount >= 200) tone = 'gold'
    return { label: `Pro ${proMatch[1]}`, tone, premium: true }
  }

  const maxMatch = normalized.match(/^max(\d+x?)?$/)
  if (maxMatch) {
    return {
      label: maxMatch[1] ? `Max ${maxMatch[1]}` : 'Max',
      tone: 'platinum',
      premium: true,
    }
  }

  if (normalized === 'plus') {
    return { label: 'Plus', tone: 'emerald', premium: false }
  }
  if (normalized === 'team') {
    return { label: 'Team', tone: 'indigo', premium: false }
  }
  if (normalized === 'enterprise') {
    return { label: 'Enterprise', tone: 'indigo', premium: true }
  }
  if (normalized === 'business') {
    return { label: 'Business', tone: 'indigo', premium: false }
  }
  if (normalized === 'free') {
    return { label: 'Free', tone: 'neutral', premium: false }
  }
  if (normalized === 'go') {
    return { label: 'Go', tone: 'emerald', premium: false }
  }

  const formatted = trimmed
    .replace(/[_-]+/g, ' ')
    .replace(/\b[a-z]/g, (ch) => ch.toUpperCase())
  return { label: formatted, tone: 'neutral', premium: false }
}

export type ResolvedAccountStatus =
  | {
      kind:
        | 'normal'
        | 'rate_limited'
        | 'exhausted'
        | 'overloaded'
        | 'paused'
        | 'disabled'
        | 'expired'
        | 'error'
        | 'unavailable'
    }
  | {
      kind: 'custom'
      rawLabel: string
    }

const STATUS_ALIASES: Record<
  string,
  Exclude<ResolvedAccountStatus['kind'], 'custom'>
> = {
  normal: 'normal',
  active: 'normal',
  ok: 'normal',
  healthy: 'normal',
  online: 'normal',
  available: 'normal',
  rate_limited: 'rate_limited',
  ratelimited: 'rate_limited',
  limited: 'rate_limited',
  throttled: 'rate_limited',
  cooldown: 'rate_limited',
  '429': 'rate_limited',
  exhausted: 'exhausted',
  quota_exhausted: 'exhausted',
  depleted: 'exhausted',
  overloaded: 'overloaded',
  busy: 'overloaded',
  congested: 'overloaded',
  paused: 'paused',
  suspended: 'paused',
  disabled: 'disabled',
  inactive: 'disabled',
  banned: 'disabled',
  expired: 'expired',
  error: 'error',
  failed: 'error',
  unhealthy: 'error',
  invalid: 'error',
  unavailable: 'unavailable',
  offline: 'unavailable',
  stale: 'unavailable',
}

export function resolveAccountStatus(
  account: UsageAccount
): ResolvedAccountStatus {
  const raw = account.status?.trim()
  if (raw) {
    const key = raw.toLowerCase().replace(/[\s-]+/g, '_')
    const mapped = STATUS_ALIASES[key]
    if (mapped) return { kind: mapped }
    return { kind: 'custom', rawLabel: raw }
  }

  if (!account.available) return { kind: 'unavailable' }

  const fiveUtil = account.usage?.five_hour?.utilization
  const sevenUtil = account.usage?.seven_day?.utilization
  if (
    (typeof fiveUtil === 'number' &&
      Number.isFinite(fiveUtil) &&
      fiveUtil >= 100) ||
    (typeof sevenUtil === 'number' &&
      Number.isFinite(sevenUtil) &&
      sevenUtil >= 100)
  ) {
    return { kind: 'exhausted' }
  }

  return { kind: 'normal' }
}

export function parseTimestampMs(
  value: string | number | null | undefined
): number | null {
  if (value === null || value === undefined || value === '') return null
  if (typeof value === 'number') {
    if (!Number.isFinite(value) || value <= 0) return null
    return value < 1e12 ? value * 1000 : value
  }
  const trimmed = value.trim()
  if (!trimmed) return null
  if (/^\d+(\.\d+)?$/.test(trimmed)) {
    const numeric = Number(trimmed)
    if (!Number.isFinite(numeric) || numeric <= 0) return null
    return numeric < 1e12 ? numeric * 1000 : numeric
  }
  const parsed = Date.parse(trimmed)
  return Number.isFinite(parsed) && parsed > 0 ? parsed : null
}

export type SubscriptionExpiryInfo = {
  timestampMs: number
  daysRemaining: number
  state: 'expired' | 'expiringSoon' | 'active'
}

export function getSubscriptionExpiryInfo(
  expiresAt: string | number | null | undefined,
  now: number
): SubscriptionExpiryInfo | null {
  const timestampMs = parseTimestampMs(expiresAt)
  if (timestampMs === null) return null
  const diffMs = timestampMs - now
  if (diffMs <= 0) {
    return { timestampMs, daysRemaining: 0, state: 'expired' }
  }
  const daysRemaining = Math.floor(diffMs / 86_400_000)
  return {
    timestampMs,
    daysRemaining,
    state: daysRemaining <= 7 ? 'expiringSoon' : 'active',
  }
}

export function formatCompactCount(
  value: number | null | undefined,
  locale: string
): string {
  if (value === null || value === undefined || !Number.isFinite(value)) {
    return '—'
  }
  const rounded = Math.max(0, Math.round(value))
  if (rounded < 10_000) return rounded.toLocaleString(locale)
  for (const [unit, divisor] of [
    ['B', 1e9],
    ['M', 1e6],
    ['K', 1e3],
  ] as const) {
    if (rounded >= divisor) {
      const scaled = rounded / divisor
      return `${scaled >= 100 ? scaled.toFixed(0) : scaled.toFixed(1)}${unit}`
    }
  }
  return rounded.toLocaleString(locale)
}
