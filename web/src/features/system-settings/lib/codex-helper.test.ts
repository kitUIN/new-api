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
import { test } from 'node:test'
import { helperPayload, helperSchema, savedHelperSchema } from './codex-helper'

const legacy = {
  config_revision: 8,
  enabled: true,
  grant_ttl_seconds: 3600,
  url: 'https://example.org/v1',
  provider_id: 'custom',
  provider_name: 'Example',
  remote_compaction: false,
  model: 'default-model',
  reasoning_effort: 'high',
  full_access: false,
  wire_api: 'responses',
}

test('WebSocket defaults to off and preserves both saved settings', () => {
  const current = savedHelperSchema.parse(legacy)
  assert.equal(current.supports_websockets, false)
  for (const supports_websockets of [true, false]) {
    const draft = helperSchema.parse({ ...current, supports_websockets })
    const saved = JSON.parse(helperPayload(draft))
    assert.equal(saved.supports_websockets, supports_websockets)
    assert.equal(
      savedHelperSchema.parse(saved).supports_websockets,
      supports_websockets
    )
  }
})

test('existing helper settings get editable one-click defaults', () => {
  const current = savedHelperSchema.parse(legacy)
  assert.deepEqual(current.quick_setup, {
    enabled: true,
    name: 'Codex Helper',
    group: '',
    quota_usd: null,
    lifetime_days: 0,
  })
  const quick_setup = {
    ...current.quick_setup,
    enabled: false,
    group: 'codex',
    quota_usd: 1.25,
    lifetime_days: 7,
  }
  assert.deepEqual(
    helperSchema.parse({ ...current, quick_setup }).quick_setup,
    quick_setup
  )
})

test('invalid key defaults cannot become unlimited keys', () => {
  const current = savedHelperSchema.parse(legacy)
  for (const invalid of [
    { name: ' ' },
    { name: '名'.repeat(17) },
    { lifetime_days: -1 },
    { lifetime_days: 0.1 },
    { quota_usd: 0 },
    { quota_usd: -10 },
  ]) {
    assert.equal(
      helperSchema.safeParse({
        ...current,
        quick_setup: { ...current.quick_setup, ...invalid },
      }).success,
      false
    )
  }
})

test('helper deployment defaults and write-only keys stay out of round trips', () => {
  const current = savedHelperSchema.parse({
    ...legacy,
    public_key: 'build-key',
    resolved_version: '1.2.3',
    manifest_sha256: 'ignored',
    signing_seed: 'must-not-be-restored',
    keys: 'must-not-be-restored',
    sealed_credentials: 'hidden',
  })
  assert.equal(current.deployment.origin, '')
  assert.equal(current.deployment.version, '')
  assert.equal(current.resolved_version, '1.2.3')
  assert.equal('manifest_sha256' in JSON.parse(helperPayload(current)), false)
  assert.equal('resolved_version' in JSON.parse(helperPayload(current)), false)
  assert.equal(current.signing_seed, '')
  assert.equal(current.keys, '')
  assert.equal(current.public_key, 'build-key')
  const saved = JSON.parse(helperPayload(current))
  for (const key of [
    'keys',
    'signing_seed',
    'public_key',
    'sealed_credentials',
  ]) {
    assert.equal(key in saved, false)
  }
  const draft = helperSchema.parse({
    ...current,
    deployment: {
      ...current.deployment,
      origin: ' https://example.org ',
      repository: 'org/helper',
    },
    keys: ' k2:replacement ',
  })
  const payload = JSON.parse(helperPayload(draft))
  assert.equal(payload.deployment.origin, 'https://example.org')
  assert.equal(payload.deployment.repository, 'org/helper')
  assert.equal(payload.keys, 'k2:replacement')
  assert.equal('signing_seed' in payload, false)
})
