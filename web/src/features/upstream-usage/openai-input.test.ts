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
} from './openai-input'

test('OpenAI OAuth requires callback input and validates optional proxies', () => {
  const input = {
    name: 'test',
    input: 'http://localhost:1455/auth/callback?code=x&state=y',
    proxy: '',
  }
  assert.ok(accountInput.safeParse(input).success)
  for (const disable_training of [false, true]) {
    assert.equal(
      accountInput.parse({ ...input, disable_training }).disable_training,
      disable_training
    )
  }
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
