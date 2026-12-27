import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  getGroupRatioValue,
  getLogGroupPricing,
  getFastModeLabel,
  getServiceTierBillingMultiplier,
  getServiceTierLabel,
} from './format'

test('token badge distinguishes an explicit regular rate from an absent rate', () => {
  assert.equal(getGroupRatioValue({ group_ratio: 1, user_group_ratio: -1 }), 1)
  assert.equal(getGroupRatioValue({ group_ratio: 0 }), 0)
  assert.equal(
    getGroupRatioValue({ group_ratio: 1, user_group_ratio: 0.5 }),
    0.5
  )
  assert.equal(getGroupRatioValue({ group_ratio: Number.NaN }), null)
  assert.equal(getGroupRatioValue({}), null)
  assert.equal(getGroupRatioValue(null), null)
})

test('ultrafast has its own label and an 8x fallback price', () => {
  const other = { service_tier: 'ultrafast' }
  assert.equal(getServiceTierLabel(other), 'ultrafast')
  assert.equal(
    getFastModeLabel(other, (key) => key),
    'Ultrafast'
  )
  assert.equal(getServiceTierBillingMultiplier(other), 8)
})

test('log prices use the recorded multiplier ahead of tier defaults', () => {
  assert.equal(
    getServiceTierBillingMultiplier({
      service_tier: 'ultrafast',
      service_tier_multiplier: 1,
    }),
    1
  )
  assert.equal(getServiceTierBillingMultiplier({ service_tier: 'fast' }), 2)
  assert.equal(getServiceTierLabel({ service_tier: 'priority' }), 'fast')
})

test('forced tiers show free acceleration without changing the group price', () => {
  for (const [tier, label] of [
    ['fast', 'Free Fast'],
    ['ultrafast', 'Free UltraFast'],
  ]) {
    const other = {
      service_tier: tier,
      service_tier_multiplier: 1,
      group_ratio: 0.3,
    }
    assert.equal(
      getFastModeLabel(other, (key) => key),
      label
    )
    assert.equal(getLogGroupPricing(other).settlement, 0.3)
  }
  assert.equal(
    getFastModeLabel(
      { service_tier: 'default', service_tier_multiplier: 1 },
      (key) => key
    ),
    ''
  )
  assert.equal(
    getFastModeLabel(
      { service_tier: 'fast', service_tier_multiplier: 2.5 },
      (key) => key
    ),
    'Fast Mode'
  )
})

test('settlement uses the frozen group before applying the service tier once', () => {
  const pricing = getLogGroupPricing({
    original_group_ratio: 0.22,
    group_ratio: 0.102,
    user_group_ratio: 0.22,
    subscription_model_ratio: 0.462,
    service_tier_multiplier: 2.5,
    tiered_actual_quota_before_group: 2500,
  })
  assert.equal(pricing.original, 0.22)
  assert.equal(pricing.effective, 0.102)
  assert.equal(pricing.settlement, 0.255)
  assert.equal(pricing.originalQuota, 1000)
})

test('legacy logs retain the unrounded rate but show original prices', () => {
  const pricing = getLogGroupPricing({
    group_ratio: 0.22,
    subscription_model_ratio: 0.462,
    tiered_actual_quota_before_group: 462,
  })
  assert.equal(pricing.settlement, 0.10164)
  assert.equal(pricing.originalQuota, 1000)
  assert.equal(getLogGroupPricing(null).settlement, 1)
  assert.equal(
    getLogGroupPricing({ subscription_model_ratio: 0 }).settlement,
    0
  )
  assert.equal(
    getLogGroupPricing({
      original_group_ratio: 0.22,
      group_ratio: 0,
      subscription_model_ratio: 0,
    }).effective,
    0
  )
})
