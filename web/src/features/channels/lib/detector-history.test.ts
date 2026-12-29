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
import { createInstance } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Channel } from '../types'
import { detectorDecision, detectorRecords } from './detector-history'

const manual = { model: 'a', tested_at: 20, decision: 'mismatch' }
const scheduled = { model: 'b', tested_at: 10, decision: 'passed' }
const state: Channel['degradation'] = {
  model: 'b',
  interval_minutes: 15,
  running_until: 0,
  next_run_at: 50,
  manual,
  scheduled,
}

test('detector history keeps legacy snapshots and sorts by time, then record ID', () => {
  assert.deepEqual(detectorRecords(undefined, 'all'), [])
  assert.deepEqual(
    detectorRecords(state, 'all').map((row) => row.result),
    [scheduled, manual]
  )
  const history = [
    { id: 3, scheduled: false, result: manual },
    { id: 2, scheduled: false, result: { ...manual, decision: 'passed' } },
  ]
  const migrated = { ...state, history }
  const all = detectorRecords(migrated, 'all')
  assert.deepEqual(
    all.map((row) => row.id),
    [-2, 2, 3]
  )
  assert.equal(all[1].result.decision, 'passed')
  assert.equal(all[2].result.decision, 'mismatch')
  assert.deepEqual(
    detectorRecords(migrated, 'scheduled').map((row) => row.result),
    [scheduled]
  )
  assert.deepEqual(
    detectorRecords(migrated, 'manual').map((row) => row.id),
    [2, 3]
  )
  assert.equal(history[0].id, 3)
})

test('dot and detail status distinguish mismatches from inconclusive checks', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'en', resources: {} })
  const t = i18n.t.bind(i18n)
  assert.equal(detectorDecision(manual, t).variant, 'danger')
  assert.equal(detectorDecision(scheduled, t).variant, 'success')
  assert.equal(
    detectorDecision({ ...manual, decision: 'request_error' }, t).variant,
    'warning'
  )
  const scored = {
    ...manual,
    decision: 'scored',
    prediction: ' A ',
    used_outputs: 3,
  }
  assert.equal(detectorDecision(scored, t).variant, 'success')
  for (const decision of ['scored', 'partial']) {
    const result = { ...scored, decision }
    assert.equal(
      detectorDecision({ ...result, prediction: 'b' }, t).variant,
      'danger'
    )
    assert.equal(
      detectorDecision({ ...result, prediction: '  ' }, t).variant,
      'warning'
    )
  }
  assert.equal(
    detectorDecision({ ...scored, decision: 'not_model' }, t).variant,
    'danger'
  )
  for (const decision of [
    'partial',
    'unscorable',
    'reference_error',
    'invalid_model',
  ]) {
    assert.equal(
      detectorDecision({ ...scored, decision }, t).variant,
      'warning'
    )
  }
})
