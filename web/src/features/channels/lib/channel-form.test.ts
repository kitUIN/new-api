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
import { channelSchema } from '../types'
import {
  CHANNEL_FORM_DEFAULT_VALUES,
  channelFormSchema,
  transformChannelToFormDefaults,
  transformFormDataToCreatePayload,
  transformFormDataToUpdatePayload,
  transformProviderToCreateDefaults,
} from './channel-form'

test('hiding group concurrency preserves inherited, unlimited and explicit limits', () => {
  assert.equal(CHANNEL_FORM_DEFAULT_VALUES.hide_group_concurrency, false)
  for (const limit of [null, 0, 12]) {
    const form = channelFormSchema.parse({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Upstream',
      models: 'test-model',
      key: 'test-key',
      other: 'test',
      remark: 'test',
      concurrency_limit: limit,
      hide_group_concurrency: true,
      settings: JSON.stringify({ custom_setting: 'preserved' }),
    })
    const payload = transformFormDataToCreatePayload(form).channel
    assert.equal(payload.concurrency_limit, limit ?? -1)
    assert.equal(JSON.parse(payload.settings!).hide_group_concurrency, true)
    const channel = channelSchema.parse({
      ...payload,
      id: 1,
      created_time: 0,
      test_time: 0,
      response_time: 0,
      balance_updated_time: 0,
    })
    const edit = transformChannelToFormDefaults(channel)
    assert.equal(edit.concurrency_limit, limit)
    assert.equal(edit.hide_group_concurrency, true)
    const update = transformFormDataToUpdatePayload(edit, 1)
    assert.equal(update.concurrency_limit, limit ?? -1)
    assert.equal(JSON.parse(update.settings!).hide_group_concurrency, true)
    const visible = transformFormDataToUpdatePayload(
      { ...edit, hide_group_concurrency: false },
      1
    )
    assert.equal(visible.concurrency_limit, limit ?? -1)
    assert.equal(
      JSON.parse(visible.settings!).hide_group_concurrency,
      undefined
    )
    assert.equal(JSON.parse(visible.settings!).custom_setting, 'preserved')
    assert.equal(
      transformChannelToFormDefaults({ ...channel, settings: '{}' })
        .hide_group_concurrency,
      false
    )
  }
})

test('compression defaults to zstd and all three choices survive create and edit', () => {
  assert.equal(CHANNEL_FORM_DEFAULT_VALUES.request_body_compression, 'zstd')
  assert.equal(CHANNEL_FORM_DEFAULT_VALUES.websocket_permessage_deflate, true)
  for (const compression of ['none', 'gzip', 'zstd'] as const) {
    const form = channelFormSchema.parse({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Compressed upstream',
      models: 'test-model',
      key: 'test-key',
      other: 'test',
      remark: 'test',
      request_body_compression: compression,
    })
    const payload = transformFormDataToCreatePayload(form).channel
    assert.equal(
      JSON.parse(payload.setting!).request_body_compression,
      compression
    )
    assert.equal(JSON.parse(payload.setting!).request_body_gzip, undefined)
    assert.equal(
      JSON.parse(payload.setting!).websocket_permessage_deflate,
      true
    )
    const stored = channelSchema.parse({
      ...payload,
      id: 1,
      created_time: 0,
      test_time: 0,
      response_time: 0,
      balance_updated_time: 0,
    })
    const edit = transformChannelToFormDefaults(stored)
    assert.equal(edit.request_body_compression, compression)
    assert.equal(edit.websocket_permessage_deflate, true)
    const disabled = transformFormDataToUpdatePayload(
      {
        ...edit,
        websocket_permessage_deflate: false,
        responses_image_urls: true,
      },
      stored.id
    )
    const reopened = transformChannelToFormDefaults({
      ...stored,
      setting: disabled.setting,
    })
    assert.equal(reopened.websocket_permessage_deflate, false)
    assert.equal(reopened.responses_image_urls, true)
    assert.equal(reopened.request_body_compression, compression)
    for (const next of ['none', 'gzip', 'zstd'] as const) {
      const updated = transformFormDataToUpdatePayload(
        { ...edit, request_body_compression: next },
        stored.id
      )
      assert.equal(JSON.parse(updated.setting!).request_body_compression, next)
    }
    for (const legacyGzip of [undefined, true, false]) {
      const legacy = transformChannelToFormDefaults({
        ...stored,
        setting: JSON.stringify({ request_body_gzip: legacyGzip }),
      })
      const expected = new Map([
        [undefined, 'zstd'],
        [true, 'gzip'],
        [false, 'none'],
      ])
      assert.equal(legacy.request_body_compression, expected.get(legacyGzip))
      assert.equal(legacy.websocket_permessage_deflate, true)
      const migrated = transformFormDataToUpdatePayload(legacy, stored.id)
      assert.equal(
        JSON.parse(migrated.setting!).request_body_compression,
        expected.get(legacyGzip)
      )
      assert.equal(JSON.parse(migrated.setting!).request_body_gzip, undefined)
      const explicit = transformChannelToFormDefaults({
        ...stored,
        setting: JSON.stringify({
          request_body_gzip: legacyGzip,
          request_body_compression: compression,
        }),
      })
      assert.equal(explicit.request_body_compression, compression)
    }
  }
})

test('upstream WebSocket is opt-in with reuse on by default and an explicit opt-out', () => {
  assert.equal(CHANNEL_FORM_DEFAULT_VALUES.use_responses_websocket, false)
  assert.equal(CHANNEL_FORM_DEFAULT_VALUES.reuse_responses_websocket, true)
  for (const type of [1, 3, 57]) {
    const form = channelFormSchema.parse({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      type,
      name: 'Upstream WebSocket',
      base_url: 'https://upstream.example',
      models: 'gpt-test',
      key: JSON.stringify({
        access_token: 'test-token',
        account_id: 'test-account',
      }),
      other: 'test',
      remark: 'test',
      use_responses_websocket: true,
      supports_responses_websocket: false,
      settings: JSON.stringify({ custom_setting: 'preserved' }),
    })
    const payload = transformFormDataToCreatePayload(form).channel
    const settings = JSON.parse(payload.settings!)
    assert.equal(settings.use_responses_websocket, true)
    assert.equal(settings.reuse_responses_websocket, undefined)
    assert.equal(settings.supports_responses_websocket, false)
    const stored = channelSchema.parse({
      ...payload,
      id: 1,
      created_time: 0,
      test_time: 0,
      response_time: 0,
      balance_updated_time: 0,
    })
    const edit = transformChannelToFormDefaults(stored)
    assert.equal(edit.use_responses_websocket, true)
    assert.equal(edit.reuse_responses_websocket, true)
    const disabled = transformFormDataToUpdatePayload(
      { ...edit, reuse_responses_websocket: false },
      stored.id
    )
    assert.ok(disabled.settings)
    assert.equal(JSON.parse(disabled.settings).reuse_responses_websocket, false)
    const reopened = transformChannelToFormDefaults({
      ...stored,
      settings: disabled.settings,
    })
    assert.equal(reopened.use_responses_websocket, true)
    assert.equal(reopened.reuse_responses_websocket, false)
    const enabled = transformFormDataToUpdatePayload(
      { ...reopened, reuse_responses_websocket: true },
      stored.id
    )
    assert.ok(enabled.settings)
    assert.equal(
      JSON.parse(enabled.settings).reuse_responses_websocket,
      undefined
    )
    assert.equal(edit.supports_responses_websocket, false)
    assert.equal(
      transformChannelToFormDefaults({ ...stored, settings: '{}' })
        .use_responses_websocket,
      false
    )
    for (const update of [
      { ...edit, use_responses_websocket: false },
      { ...edit, type: 14 },
    ]) {
      const updated = transformFormDataToUpdatePayload(update, stored.id)
      const settings = JSON.parse(updated.settings!)
      assert.equal(settings.use_responses_websocket, undefined)
      assert.equal(settings.reuse_responses_websocket, undefined)
      assert.equal(settings.custom_setting, 'preserved')
    }
  }
})

test('disabled users are channel-specific and can be cleared without removing client rules', () => {
  const form = channelFormSchema.parse({
    ...CHANNEL_FORM_DEFAULT_VALUES,
    name: 'User restrictions',
    key: 'test-key',
    models: 'test-model',
    other: 'test',
    remark: 'test',
    disabled_user_ids: [7, 42, 7],
    codex_access: 'deny',
  })
  const payload = transformFormDataToCreatePayload(form).channel
  assert.deepEqual(JSON.parse(payload.settings!).disabled_user_ids, [7, 42])
  const stored = channelSchema.parse({
    ...payload,
    id: 1,
    created_time: 0,
    test_time: 0,
    response_time: 0,
    balance_updated_time: 0,
  })
  const edit = transformChannelToFormDefaults(stored)
  assert.deepEqual(edit.disabled_user_ids, [7, 42])
  const update = transformFormDataToUpdatePayload(
    { ...edit, type: 14 },
    stored.id
  )
  assert.deepEqual(JSON.parse(update.settings!).disabled_user_ids, [7, 42])
  const cleared = transformFormDataToUpdatePayload(
    { ...edit, disabled_user_ids: [] },
    stored.id
  )
  assert.equal(JSON.parse(cleared.settings!).disabled_user_ids, undefined)
  assert.equal(JSON.parse(cleared.settings!).client_restrictions.codex, 'deny')
  assert.deepEqual(
    transformChannelToFormDefaults({ ...stored, settings: '{}' })
      .disabled_user_ids,
    []
  )
  for (const id of [0, -1, 1.5, '42']) {
    assert.equal(
      channelFormSchema.safeParse({ ...form, disabled_user_ids: [id] }).success,
      false
    )
  }
})

test('client restrictions survive create, edit, channel type change and removal', () => {
  for (const type of [1, 14, 33]) {
    for (const codexAccess of ['unrestricted', 'deny', 'allow_only'] as const) {
      for (const claudeCodeAccess of [
        'unrestricted',
        'deny',
        'allow_only',
      ] as const) {
        const form = channelFormSchema.parse({
          ...CHANNEL_FORM_DEFAULT_VALUES,
          type,
          name: 'Client restriction',
          models: 'claude-test',
          key: 'test-key',
          other: 'test',
          remark: 'test',
          group: ['default'],
          codex_access: codexAccess,
          claude_code_access: claudeCodeAccess,
          settings: JSON.stringify({ custom_setting: 'preserved' }),
        })
        const payload = transformFormDataToCreatePayload(form).channel
        const expectedRules =
          codexAccess === 'unrestricted' && claudeCodeAccess === 'unrestricted'
            ? undefined
            : { codex: codexAccess, claude_code: claudeCodeAccess }
        assert.deepEqual(
          JSON.parse(payload.settings!).client_restrictions,
          expectedRules
        )

        const stored = channelSchema.parse({
          ...payload,
          id: 1,
          created_time: 0,
          test_time: 0,
          response_time: 0,
          balance_updated_time: 0,
        })
        const edit = transformChannelToFormDefaults(stored)
        assert.equal(edit.codex_access, codexAccess)
        assert.equal(edit.claude_code_access, claudeCodeAccess)
        const changedType = transformFormDataToUpdatePayload(
          { ...edit, type: 14 },
          stored.id
        )
        assert.deepEqual(
          JSON.parse(changedType.settings!).client_restrictions,
          expectedRules
        )
        const updated = transformFormDataToUpdatePayload(
          {
            ...edit,
            type: 14,
            codex_access: 'unrestricted',
            claude_code_access: 'unrestricted',
          },
          stored.id
        )
        const settings = JSON.parse(updated.settings!)
        assert.equal(settings.client_restrictions, undefined)
        assert.equal(settings.disable_claude_code, undefined)
        assert.equal(settings.custom_setting, 'preserved')
        assert.equal(
          transformChannelToFormDefaults({ ...stored, settings: '{}' })
            .claude_code_access,
          'unrestricted'
        )
      }
    }
  }
})

test('managed Codex tiers default on and preserve an explicit opt-out', () => {
  const channel = channelSchema.parse({
    ...transformFormDataToCreatePayload({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Codex',
      models: 'gpt-6.3-astra',
      other: 'test',
      remark: 'test',
      key: 'test-key',
    }).channel,
    id: 1,
    type: 57,
    openai_account_id: 42,
    created_time: 0,
    test_time: 0,
    response_time: 0,
    balance_updated_time: 0,
    settings: '{}',
  })
  const form = transformChannelToFormDefaults(channel)
  assert.equal(form.service_tier_mode, 'passthrough')
  assert.equal(
    transformChannelToFormDefaults({
      ...channel,
      settings: '{"allow_service_tier":false}',
    }).service_tier_mode,
    'disabled'
  )
  assert.equal(
    transformChannelToFormDefaults({ ...channel, openai_account_id: 0 })
      .service_tier_mode,
    'disabled'
  )
  assert.equal(
    transformChannelToFormDefaults({
      ...channel,
      type: 1,
      settings: '{"allow_service_tier":true}',
    }).service_tier_mode,
    'passthrough'
  )
  for (const mode of [
    'disabled',
    'passthrough',
    'fast',
    'ultrafast',
  ] as const) {
    const update = transformFormDataToUpdatePayload(
      { ...form, service_tier_mode: mode },
      channel.id
    )
    const settings = JSON.parse(update.settings!)
    assert.equal(settings.service_tier_mode, mode)
    assert.equal(settings.allow_service_tier, mode === 'passthrough')
    assert.equal(
      transformChannelToFormDefaults({ ...channel, ...update })
        .service_tier_mode,
      mode
    )
  }
})

test('service tier schedules preserve UTC+8 seconds, support cancellation and expire into the target mode', () => {
  const form = channelFormSchema.parse({
    ...CHANNEL_FORM_DEFAULT_VALUES,
    type: 1,
    name: 'Scheduled channel',
    models: 'gpt-test',
    key: 'test-key',
    other: 'test',
    remark: 'test',
    service_tier_mode: 'fast',
    service_tier_schedule: { at: '2099-01-02T03:04:05', mode: 'passthrough' },
  })
  const payload = transformFormDataToCreatePayload(form).channel
  const settings = JSON.parse(payload.settings!)
  assert.deepEqual(settings.service_tier_schedule, {
    at: Date.UTC(2099, 0, 1, 19, 4, 5) / 1000,
    mode: 'passthrough',
  })
  const channel = channelSchema.parse({
    ...payload,
    id: 12,
    created_time: 0,
    test_time: 0,
    response_time: 0,
    balance_updated_time: 0,
  })
  const edit = transformChannelToFormDefaults(channel)
  assert.deepEqual(edit.service_tier_schedule, form.service_tier_schedule)
  assert.equal(edit.service_tier_mode, 'fast')
  const cancel = transformFormDataToUpdatePayload(
    { ...edit, service_tier_schedule: null },
    channel.id
  )
  assert.equal(JSON.parse(cancel.settings!).service_tier_schedule, undefined)
  assert.equal(JSON.parse(cancel.settings!).service_tier_mode, 'fast')
  settings.service_tier_schedule.at = 1
  const expired = transformChannelToFormDefaults({
    ...channel,
    settings: JSON.stringify(settings),
  })
  assert.equal(expired.service_tier_mode, 'passthrough')
  assert.equal(expired.service_tier_schedule, null)
  const saved = transformFormDataToUpdatePayload(expired, channel.id)
  assert.equal(JSON.parse(saved.settings!).service_tier_mode, 'passthrough')
  assert.equal(JSON.parse(saved.settings!).service_tier_schedule, undefined)
  for (const at of ['', '2020-01-01T01:02:03', '2099-02-30T00:00:00']) {
    assert.equal(
      channelFormSchema.safeParse({
        ...form,
        service_tier_schedule: { at, mode: 'disabled' },
      }).success,
      false
    )
  }
  const zeroSeconds = transformFormDataToUpdatePayload(
    {
      ...edit,
      service_tier_schedule: { at: '2099-01-02T03:04', mode: 'fast' },
    },
    channel.id
  )
  assert.equal(
    JSON.parse(zeroSeconds.settings!).service_tier_schedule.at,
    Date.UTC(2099, 0, 1, 19, 4) / 1000
  )
})

test('legacy Claude Code switch migrates and can be cleared without losing other settings', () => {
  const channel = channelSchema.parse({
    ...transformFormDataToCreatePayload({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Legacy channel',
      models: 'claude-test',
      key: 'test-key',
      other: 'test',
      remark: 'test',
    }).channel,
    id: 1,
    created_time: 0,
    test_time: 0,
    response_time: 0,
    balance_updated_time: 0,
    settings: JSON.stringify({
      disable_claude_code: true,
      custom_setting: 'preserved',
    }),
  })
  const edit = transformChannelToFormDefaults(channel)
  assert.equal(edit.codex_access, 'unrestricted')
  assert.equal(edit.claude_code_access, 'deny')
  const migrated = JSON.parse(
    transformFormDataToUpdatePayload(edit, channel.id).settings!
  )
  assert.deepEqual(migrated.client_restrictions, {
    codex: 'unrestricted',
    claude_code: 'deny',
  })
  assert.equal(migrated.disable_claude_code, undefined)
  assert.equal(migrated.custom_setting, 'preserved')
  const cleared = JSON.parse(
    transformFormDataToUpdatePayload(
      { ...edit, claude_code_access: 'unrestricted' },
      channel.id
    ).settings!
  )
  assert.equal(cleared.client_restrictions, undefined)
  assert.equal(cleared.disable_claude_code, undefined)
  assert.equal(cleared.custom_setting, 'preserved')
  const explicit = transformChannelToFormDefaults({
    ...channel,
    settings: JSON.stringify({
      disable_claude_code: true,
      client_restrictions: {},
    }),
  })
  assert.equal(explicit.claude_code_access, 'unrestricted')
})

test('invalid client access rules are rejected by the form', () => {
  for (const field of ['codex_access', 'claude_code_access']) {
    const result = channelFormSchema.safeParse({
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'Invalid rule',
      models: 'test',
      key: 'test-key',
      [field]: 'unknown',
    })
    assert.equal(result.success, false)
    assert.ok(result.error?.issues.some((issue) => issue.path[0] === field))
  }
})

test('channel edits preserve legacy schedules, explicit Juice and temporary URL settings', () => {
  const existing = channelSchema.parse({
    id: 1,
    name: 'Existing channel',
    type: 1,
    key: '',
    status: 1,
    models: 'gpt-5',
    created_time: 0,
    test_time: 0,
    response_time: 0,
    balance_updated_time: 0,
    setting: '{"responses_image_urls":true}',
    settings: '{"juice_test_enabled":true}',
  })
  const form = transformChannelToFormDefaults(existing)
  const payload = transformFormDataToUpdatePayload(form, existing.id)
  assert.equal(form.auto_test_enabled, true)
  assert.equal(JSON.parse(payload.settings!).auto_test_enabled, true)
  assert.equal(JSON.parse(payload.setting!).responses_image_urls, true)
  assert.equal(JSON.parse(payload.settings!).juice_test_enabled, true)
  const disabled = transformFormDataToUpdatePayload(
    { ...form, auto_test_enabled: false },
    existing.id
  )
  assert.ok(disabled.settings)
  assert.equal(
    transformChannelToFormDefaults({ ...existing, settings: disabled.settings })
      .auto_test_enabled,
    false
  )
})

test('new channels start unassigned with Juice and temporary URLs off', () => {
  const sourceChannel = channelSchema.parse({
    id: 1,
    name: 'Existing channel',
    key: 'test-key',
    type: 14,
    status: 1,
    models: 'claude-sonnet-5-5',
    group:
      'codex-pro-正价菲区,codex-pro-正价luna,grok-正价,codex-pro正价,codex-pro-正价,codex-plus-正价luna',
    created_time: 0,
    test_time: 0,
    response_time: 0,
    balance_updated_time: 0,
  })
  const providerDefaults = transformProviderToCreateDefaults({
    id: 'provider-58',
    key: 'provider-58',
    is_provider: true,
    provider_id: 58,
    name: 'Provider',
    base_url: 'http://provider.example',
    status: 1,
    group: sourceChannel.group,
    used_quota: 0,
    response_time: 0,
    priority: null,
    weight: null,
    channel_count: 1,
    enabled_count: 1,
    children: [sourceChannel],
  })

  assert.equal(Object.hasOwn(CHANNEL_FORM_DEFAULT_VALUES, 'group'), false)
  assert.equal(CHANNEL_FORM_DEFAULT_VALUES.auto_test_enabled, false)
  const optedIn = transformFormDataToCreatePayload({
    ...providerDefaults,
    auto_test_enabled: true,
  })
  assert.equal(JSON.parse(optedIn.channel.settings!).auto_test_enabled, true)
  assert.equal(Object.hasOwn(providerDefaults, 'group'), false)
  assert.equal(
    Object.hasOwn(transformChannelToFormDefaults(sourceChannel), 'group'),
    false
  )

  for (const mode of ['single', 'batch', 'multi_to_single'] as const) {
    const form = {
      ...providerDefaults,
      name: 'New channel',
      key: 'test-key',
      multi_key_mode: mode,
      // Simulate stale form state left by an older client.
      group: sourceChannel.group.split(','),
    }
    const payload = transformFormDataToCreatePayload(form)
    const request = JSON.parse(JSON.stringify(payload))
    assert.equal(request.mode, mode)
    assert.equal(
      JSON.parse(request.channel.setting).responses_image_urls,
      false
    )
    assert.equal(JSON.parse(request.channel.settings).juice_test_enabled, false)
    assert.equal(JSON.parse(request.channel.settings).auto_test_enabled, false)
    assert.equal(
      JSON.parse(request.channel.setting).request_body_compression,
      'zstd'
    )
    assert.equal(Object.hasOwn(request.channel, 'group'), false)
    assert.equal(request.channel.provider_id, 58)
    assert.equal(request.channel.models, sourceChannel.models)
    assert.equal(request.channel.base_url, 'http://provider.example')
    assert.equal(Object.hasOwn(channelFormSchema.parse(form), 'group'), false)
    assert.equal(
      Object.hasOwn(transformFormDataToUpdatePayload(form, 1), 'group'),
      false
    )
  }
})

test('degradation checks retain non-streaming schedules and stay out of channel edits', () => {
  const degradation = {
    model: 'alias',
    stream: false,
    interval_minutes: 30,
    next_run_at: 12345,
    running_until: 0,
    manual: null,
    scheduled: {
      model: 'alias',
      tested_at: 123,
      decision: 'mismatch',
      checks: [
        { prompt: '叮咚鸡', expected: '大狗叫', status: 'passed' },
        { prompt: 'ciallo', expected: '(∠・ω< )', status: 'mismatch' },
      ],
    },
  }
  const channel = channelSchema.parse({
    id: 1,
    name: 'Channel',
    key: '',
    type: 1,
    status: 1,
    models: 'alias',
    created_time: 0,
    test_time: 0,
    response_time: 0,
    balance_updated_time: 0,
    degradation,
  })
  assert.deepEqual(channel.degradation, degradation)
  const form = transformChannelToFormDefaults(channel)
  const payload = transformFormDataToUpdatePayload(form, channel.id)
  assert.equal(Object.hasOwn(payload, 'degradation'), false)
})
