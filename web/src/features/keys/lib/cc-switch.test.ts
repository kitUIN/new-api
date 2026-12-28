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
  ccSwitchPreferences,
  type CCSwitchPreferences,
} from '../../../lib/cc-switch'
import { buildCCSwitchURL } from './cc-switch'

const preferences: CCSwitchPreferences = {
  model: 'test/"模型"&v2',
  reasoning_effort: 'xhigh',
  websocket: true,
  context_window: 1000000,
  auto_compact_token_limit: 800000,
}

function params(app: string, codex?: CCSwitchPreferences) {
  const url = buildCCSwitchURL(
    app,
    'Custom & 名称',
    app === 'codex' ? {} : { model: 'primary', sonnetModel: 'sonnet' },
    'sk-test',
    'usage-test',
    55,
    'https://example.test/v1/',
    codex
  )
  assert.equal(url.startsWith('ccswitch://v1/import?'), true)
  return new URL(url).searchParams
}

describe('CC Switch provider link', () => {
  test('uses a fixed OpenAI route independently of the display name and model', () => {
    const link = params('codex', preferences)
    assert.equal(link.get('name'), 'Custom & 名称')
    assert.equal(link.get('endpoint'), 'https://example.test/v1')
    assert.equal(link.get('model'), preferences.model)
    assert.equal(link.get('configFormat'), 'toml')
    assert.equal(link.get('usageBaseUrl'), 'https://example.test')
    assert.equal(link.get('usageAccessToken'), 'usage-test')
    assert.equal(link.get('apiKey'), 'sk-test')
    assert.equal(
      atob(link.get('config')!),
      [
        'model_provider = "custom"',
        'model_reasoning_effort = "xhigh"',
        'model_context_window = 1000000',
        'model_auto_compact_token_limit = 800000',
        '',
        '[model_providers.custom]',
        'name = "OpenAI"',
        'wire_api = "responses"',
        'supports_websockets = true',
      ].join('\n')
    )
  })
  test('omits unset limits and preserves explicit WebSocket off', () => {
    const link = params('codex', {
      model: 'model',
      reasoning_effort: 'high',
      websocket: false,
    })
    const toml = atob(link.get('config')!)
    assert.match(toml, /supports_websockets = false/)
    assert.doesNotMatch(toml, /context_window/)
    assert.doesNotMatch(toml, /compact_token_limit/)
  })
  test('other applications keep model parameters without Codex settings', () => {
    for (const app of ['claude', 'gemini']) {
      const link = params(app)
      assert.equal(link.get('model'), 'primary')
      assert.equal(link.has('config'), false)
      assert.equal(link.has('configFormat'), false)
    }
  })
  test('validates token counts, model and effort before encoding', () => {
    const valid = (change: Record<string, unknown>) =>
      ccSwitchPreferences.safeParse({ ...preferences, ...change }).success
    assert.equal(valid({ auto_compact_token_limit: 900000 }), true)
    for (const change of [
      { model: ' ' },
      { model: 'name\nother' },
      { reasoning_effort: 'unknown' },
      { auto_compact_token_limit: 900001 },
      { context_window: 0 },
      { auto_compact_token_limit: 0.2 },
    ]) {
      assert.equal(valid(change), false)
    }
  })
})
