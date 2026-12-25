import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  joinPrices,
  parsePriceRow,
  splitPrices,
  pricingUpdates,
} from './usd-prices'

test('direct prices round-trip independently and keep explicit zeroes', () => {
  const prices = {
    m: {
      input: 0,
      output: 1.5,
      cache_read: 0,
      cache_write: 2,
      cache_write_1h: 3,
      image: 1,
      audio_input: 5,
      audio_output: 0,
    },
  }
  const fields = splitPrices(JSON.stringify(prices))
  assert.deepEqual(JSON.parse(joinPrices(fields)), prices)
  assert.deepEqual(
    parsePriceRow({
      input: '0',
      output: '1.5',
      cache_read: '',
      audio_output: '0',
    }),
    { input: 0, output: 1.5, audio_output: 0 }
  )
  const updates = pricingUpdates({ ...fields, ModelPrice: '{}' })
  assert.deepEqual(
    updates.map((item) => item.key),
    ['ModelPricing']
  )
})
test('clearing all fields removes a price, incomplete rows cannot become free', () => {
  assert.equal(parsePriceRow({ input: '', output: '' }), undefined)
  assert.throws(() => parsePriceRow({ input: '1' }))
  assert.throws(() => parsePriceRow({ input: '-1', output: '1' }))
  assert.throws(() =>
    joinPrices({ ...splitPrices('{}'), OutputPrice: '{"m":2}' })
  )
})
