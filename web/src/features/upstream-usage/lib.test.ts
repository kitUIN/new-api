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
import {
  estimateUsageCapacity,
  formatCompactCount,
  formatResetCountdown,
  getSubscriptionExpiryInfo,
  maskEmail,
  nextUsageReset,
  parseSubscriptionTier,
  parseTimestampMs,
  projectWindowUsage,
  remainingUsage,
  resolveAccountStatus,
  usageColor,
  usageTone,
} from './lib'
import { usageProviderSchema } from './schema'
import type { UsageAccount } from './types'

function account(id: number, five: number, seven: number): UsageAccount {
  const window = (utilization: number) => ({
    utilization,
    resets_at: '',
    remaining_seconds: 0,
    window_stats: null,
  })
  return {
    id,
    account_id: id,
    available: true,
    groups: ['a'],
    fetched_at: 1,
    last_error: '',
    usage: {
      updated_at: '',
      five_hour: window(five),
      seven_day: window(seven),
    },
  }
}

describe('usage projections', () => {
  const hour = 3_600_000
  const now = Date.parse('2026-12-27T02:00:00Z')
  const sample = {
    used: 20,
    durationSeconds: 18000,
    resetAt: now + 3 * hour,
    remainingSeconds: 3 * 3600,
    updatedAt: now,
    now,
  }

  test('uses the individual snapshot even when the other window updates later', () => {
    const later = now + hour
    assert.deepEqual(
      projectWindowUsage({ ...sample, updatedAt: later, now: later }),
      { remaining: 50, at: now + 3 * hour }
    )
  })

  test('uses the update time when the upstream omits the countdown', () => {
    assert.deepEqual(
      projectWindowUsage({
        used: 50,
        durationSeconds: 7 * 86400,
        resetAt: now + 5 * 24 * hour,
        updatedAt: now,
        now: now + hour,
      }),
      { remaining: 0, at: now + 2 * 24 * hour }
    )
  })

  test('skips invalid, idle, exhausted or stale samples', () => {
    for (const used of [null, NaN, -1, 0, 100, 101]) {
      assert.equal(projectWindowUsage({ ...sample, used }), null)
    }
    for (const patch of [
      { durationSeconds: 86400 },
      { resetAt: null },
      { resetAt: now },
      { remainingSeconds: 5 * 3600 },
      { remainingSeconds: 2 * 3600 },
      { used: 80, now: now + hour },
    ]) {
      assert.equal(projectWindowUsage({ ...sample, ...patch }), null)
    }
  })
})

describe('upstream usage battery', () => {
  const stats = (cost: number) => ({ cost, tokens: 100, standard_cost: 1 })

  test('a known window with unknown utilization is not an unused window', () => {
    const entry = account(1, 50, 0)
    const week = entry.usage!.seven_day!
    week.utilization = null
    week.window_id = 'opaque'
    assert.equal(remainingUsage([entry], 'seven_day'), null)
    assert.equal(remainingUsage([entry], 'five_hour'), 50)
    assert.equal(estimateUsageCapacity(week), null)
  })
  test('reset countdown uses days/hours or hours/minutes and clamps elapsed resets', () => {
    const now = Date.parse('2026-09-28T00:00:00Z')
    assert.equal(formatResetCountdown(now + 49 * 3600000, now), '2d 1h')
    assert.equal(formatResetCountdown(now + 24 * 3600000, now), '1d 0h')
    assert.equal(
      formatResetCountdown(now + 23 * 3600000 + 45 * 60000, now),
      '23h 45m'
    )
    assert.equal(formatResetCountdown(now + 1000, now), '0h 1m')
    assert.equal(formatResetCountdown(now - 1000, now), '0h 0m')
  })
  test('groups count down to the earliest account reset without inventing missing dates', () => {
    const first = account(1, 100, 100)
    const second = account(2, 100, 100)
    first.usage!.seven_day!.resets_at = '2026-09-30T00:00:00+08:00'
    second.usage!.seven_day!.resets_at = '2026-09-29T00:00:00+08:00'
    assert.equal(
      nextUsageReset([first, second]),
      Date.parse(second.usage!.seven_day!.resets_at)
    )
    assert.equal(nextUsageReset([]), null)
    second.usage!.seven_day!.resets_at = ''
    assert.equal(nextUsageReset([first, second]), null)
  })
  test('estimates total capacity from utilization, not time elapsed', () => {
    const window = {
      utilization: 20,
      resets_at: '',
      remaining_seconds: 0,
      window_stats: {
        cost: 78,
        tokens: 46000000,
        requests: 10,
        standard_cost: 90,
      },
    }
    assert.deepEqual(estimateUsageCapacity(window), {
      cost: 390,
      tokens: 230000000,
    })
    assert.deepEqual(estimateUsageCapacity({ ...window, utilization: 100 }), {
      cost: 78,
      tokens: 46000000,
    })
    for (const utilization of [0, -1, 101, NaN, Infinity]) {
      assert.equal(estimateUsageCapacity({ ...window, utilization }), null)
    }
    assert.equal(estimateUsageCapacity({ ...window, window_stats: null }), null)
    assert.equal(
      estimateUsageCapacity({
        ...window,
        window_stats: { ...window.window_stats, cost: Infinity },
      }),
      null
    )
  })
  test('invalid URLs produce validation errors without throwing', () => {
    for (const base_url of [
      'invalid',
      'ftp://example.com',
      'https://user:password@example.com',
    ]) {
      assert.equal(
        usageProviderSchema.safeParse({
          base_url,
          access_token: '',
          refresh_token: '',
          interval_minutes: 5,
          name: '',
        }).success,
        false
      )
    }
  })
  test('uses total spend and total estimated capacity for each window', () => {
    const first = account(1, 90, 20)
    const second = account(2, 10, 80)
    // Card-only pricing must not change the weights of the group battery.
    first.usage!.seven_day!.window_stats = {
      ...stats(20),
      cost_without_long_context: 10,
    }
    second.usage!.seven_day!.window_stats = stats(240)
    first.usage!.five_hour!.window_stats = stats(45)
    second.usage!.five_hour!.window_stats = stats(15)

    // 7d: 260 of 400 spent. 5h: 60 of 200 spent. Both simple averages are 50%.
    assert.equal(remainingUsage([first, second], 'seven_day'), 35)
    assert.equal(remainingUsage([first, second], 'five_hour'), 70)
  })
  test('fully spent accounts give exactly zero even with decimal costs', () => {
    const accounts = [account(1, 100, 100), account(2, 100, 100)]
    for (const entry of accounts) {
      entry.usage!.seven_day!.window_stats = stats(0.45)
    }
    assert.equal(remainingUsage(accounts, 'seven_day'), 0)
  })
  test('keeps all accounts in the fallback when capacity cannot be estimated', () => {
    const accounts = [account(1, 0, 30), account(2, 80, 90)]
    accounts[0].usage!.five_hour!.window_stats = stats(0)
    accounts[1].usage!.five_hour!.window_stats = stats(80)
    assert.equal(remainingUsage(accounts, 'seven_day'), 40)
    assert.equal(remainingUsage(accounts, 'five_hour'), 60)
    assert.equal(remainingUsage([account(1, 0, 0)], 'five_hour'), 100)
    assert.equal(remainingUsage([account(1, 100, 100)], 'five_hour'), 0)
  })
  test('missing, failed and stale accounts must not imply available capacity', () => {
    assert.equal(remainingUsage([], 'seven_day'), null)
    assert.equal(
      remainingUsage(
        [account(1, 0, 0), { ...account(2, 0, 0), available: false }],
        'seven_day'
      ),
      null
    )
    const missing = account(1, 0, 0)
    missing.usage!.five_hour = null
    assert.equal(remainingUsage([missing], 'five_hour'), null)
    assert.equal(remainingUsage([missing], 'seven_day'), 100)
  })
  test('color thresholds include 10 and 30 in yellow', () => {
    assert.match(usageColor(9.9), /red/)
    assert.match(usageColor(10), /yellow/)
    assert.match(usageColor(30), /yellow/)
    assert.match(usageColor(30.1), /green/)
    assert.match(usageColor(null), /muted/)
  })
  test('usageTone aligns with remaining thresholds', () => {
    assert.match(usageTone(5).bar, /rose/)
    assert.match(usageTone(10).bar, /amber/)
    assert.match(usageTone(30).bar, /amber/)
    assert.match(usageTone(50).bar, /emerald/)
    assert.match(usageTone(null).text, /muted/)
  })
  test('maskEmail preserves pre-masked values and redacts raw addresses', () => {
    assert.equal(maskEmail(null), null)
    assert.equal(maskEmail('   '), null)
    assert.equal(maskEmail('a***@gmail.com'), 'a***@gmail.com')
    assert.equal(maskEmail('alice@openai.com'), 'al***@openai.com')
    assert.equal(maskEmail('ab@openai.com'), 'a***@openai.com')
  })
  test('parseSubscriptionTier formats OpenAI and common subscription tiers', () => {
    assert.deepEqual(parseSubscriptionTier('pro500'), {
      label: 'Pro 500',
      tone: 'platinum',
      premium: true,
    })
    assert.deepEqual(parseSubscriptionTier('pro_200'), {
      label: 'Pro 200',
      tone: 'gold',
      premium: true,
    })
    assert.deepEqual(parseSubscriptionTier('pro100'), {
      label: 'Pro 100',
      tone: 'sapphire',
      premium: true,
    })
    for (const alias of ['prolite', ' Pro_Lite ', 'PRO-LITE']) {
      assert.deepEqual(
        parseSubscriptionTier(alias),
        parseSubscriptionTier('pro100')
      )
    }
    assert.deepEqual(
      parseSubscriptionTier('pro'),
      parseSubscriptionTier('pro200')
    )
    assert.deepEqual(parseSubscriptionTier('plus'), {
      label: 'Plus',
      tone: 'emerald',
      premium: false,
    })
    assert.deepEqual(parseSubscriptionTier('max_20x'), {
      label: 'Max 20x',
      tone: 'platinum',
      premium: true,
    })
    assert.equal(parseSubscriptionTier(''), null)
  })
  test('resolveAccountStatus maps explicit statuses and derives sensible fallbacks', () => {
    assert.deepEqual(
      resolveAccountStatus({ ...account(1, 20, 30), status: 'rate_limited' }),
      { kind: 'rate_limited' }
    )
    assert.deepEqual(
      resolveAccountStatus({ ...account(1, 20, 30), status: 'active' }),
      { kind: 'normal' }
    )
    assert.deepEqual(
      resolveAccountStatus({ ...account(1, 20, 30), status: 'maintenance' }),
      { kind: 'custom', rawLabel: 'maintenance' }
    )
    assert.deepEqual(
      resolveAccountStatus({ ...account(1, 20, 30), available: false }),
      { kind: 'unavailable' }
    )
    assert.deepEqual(resolveAccountStatus(account(1, 100, 30)), {
      kind: 'exhausted',
    })
    assert.deepEqual(resolveAccountStatus(account(1, 20, 30)), {
      kind: 'normal',
    })
  })
  test('getSubscriptionExpiryInfo parses ISO strings, Unix seconds and ms', () => {
    const now = Date.parse('2026-12-12T00:00:00Z')
    assert.equal(parseTimestampMs(0), null)
    assert.equal(parseTimestampMs('invalid'), null)
    assert.equal(parseTimestampMs(1_800_000_000), 1_800_000_000_000)

    const active = getSubscriptionExpiryInfo('2027-01-11T00:00:00Z', now)
    assert.equal(active?.state, 'active')
    assert.equal(active?.daysRemaining, 30)

    const soon = getSubscriptionExpiryInfo('2026-12-15T12:00:00Z', now)
    assert.equal(soon?.state, 'expiringSoon')
    assert.equal(soon?.daysRemaining, 3)

    const expired = getSubscriptionExpiryInfo('2026-12-10T00:00:00Z', now)
    assert.equal(expired?.state, 'expired')
    assert.equal(expired?.daysRemaining, 0)
  })
  test('formatCompactCount formats small counts verbatim and large counts compactly', () => {
    assert.equal(formatCompactCount(null, 'en-US'), '—')
    assert.equal(formatCompactCount(4280, 'en-US'), '4,280')
    assert.equal(formatCompactCount(12_500, 'en-US'), '12.5K')
    assert.equal(formatCompactCount(1_250_000, 'en-US'), '1.3M')
  })
})
