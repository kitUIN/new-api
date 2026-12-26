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
import {
  accountInput,
  channelInput,
  splitModels,
  proxyFormSchema,
  proxyLines,
  quotaInput,
  resetInput,
} from './openai-input'

test('OAuth session cutoff must be disabled or below the hard limit', () => {
  const valid = (quota_percent: number, new_session_percent: number) =>
    quotaInput.safeParse({ quota_percent, new_session_percent }).success
  assert.ok(valid(100, 0))
  assert.ok(valid(90, 80))
  for (const [limit, cutoff] of [
    [101, 0],
    [0, 0],
    [80, 80],
    [70, 80],
    [100, -1],
    [80.5, 40],
  ]) {
    assert.equal(valid(limit, cutoff), false)
  }
})

test('Reset card thresholds and one-time schedule require an explicit valid choice', () => {
  const disabled = { five_hour: 0, seven_day: 0, scheduled: '' }
  assert.ok(resetInput.safeParse(disabled).success)
  assert.ok(
    resetInput.safeParse({
      five_hour: 0.1,
      seven_day: 100,
      scheduled: '2099-01-01T01:02:03',
    }).success
  )
  for (const five_hour of [-1, 0.05, 101, Number.NaN]) {
    assert.ok(!resetInput.safeParse({ ...disabled, five_hour }).success)
  }
  for (const scheduled of ['2001-01-01T00:00', 'invalid']) {
    assert.ok(!resetInput.safeParse({ ...disabled, scheduled }).success)
  }
})

test('OpenAI OAuth requires callback input and validates optional proxies', () => {
  const input = {
    name: 'test',
    input: 'http://localhost:1455/auth/callback?code=x&state=y',
    proxy: '',
  }
  assert.ok(accountInput.safeParse(input).success)
  assert.ok(
    accountInput.safeParse({ ...input, proxy: 'socks5://localhost:1080' })
      .success
  )
  assert.ok(!accountInput.safeParse({ ...input, input: '   ' }).success)
  assert.ok(
    !accountInput.safeParse({
      ...input,
      input: 'http://localhost:1455/auth/callback?code=x',
    }).success
  )
  assert.ok(!accountInput.safeParse({ ...input, input: 'a raw token' }).success)
  assert.ok(
    !accountInput.safeParse({ ...input, proxy: 'file:///test' }).success
  )
})

test('Codex channels deduplicate models and preserve explicit unlimited concurrency', () => {
  const channel = {
    name: 'Dev',
    models: 'gpt-5, gpt-5.4，gpt-5\ngpt-5.1',
    concurrency_limit: 0,
  }
  assert.deepEqual(splitModels(channel.models), ['gpt-5', 'gpt-5.4', 'gpt-5.1'])
  assert.equal(channelInput.parse(channel).concurrency_limit, 0)
  const ws = channelInput.parse({
    ...channel,
    supports_responses_websocket: false,
    use_responses_websocket: true,
    reuse_responses_websocket: false,
  })
  assert.equal(ws.supports_responses_websocket, false)
  assert.equal(ws.use_responses_websocket, true)
  assert.equal(ws.reuse_responses_websocket, false)
  assert.ok(!channelInput.safeParse({ ...channel, models: ',，\n' }).success)
  assert.ok(
    !channelInput.safeParse({ ...channel, concurrency_limit: -2 }).success
  )
})

test('proxy list accepts authenticated URLs, validates batches and keeps credentials on rename', () => {
  const addresses =
    'http://user:pass@localhost:8080\r\n\nsocks5h://localhost:1080\nhttp://user:pass@localhost:8080'
  assert.deepEqual(proxyLines(addresses, 'EU'), [
    { name: 'EU #1', url: 'http://user:pass@localhost:8080' },
    { name: 'EU #2', url: 'socks5h://localhost:1080' },
  ])
  const create = proxyFormSchema(false)
  assert.ok(create.safeParse({ name: '', addresses }).success)
  for (const url of [
    '',
    'http://',
    'ftp://proxy:21',
    'socks5://proxy',
    'http://proxy:0',
    'http://proxy/read?secret=1',
  ]) {
    assert.ok(!create.safeParse({ name: 'test', addresses: url }).success)
  }
  assert.ok(
    proxyFormSchema(true).safeParse({ name: 'renamed', addresses: '' }).success
  )
  assert.ok(
    !proxyFormSchema(true).safeParse({ name: 'renamed', addresses }).success
  )
})
