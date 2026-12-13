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
import { LOG_TYPE_FILTER_VALUES } from '../constants'
import { buildSearchParams } from './filter'
import {
  buildApiParams,
  buildQueryParams,
  buildTodayUserStatsParams,
  formatChannelAffinitySessionKey,
  getChannelAffinitySessionKey,
  getLogCompactionLabel,
  getLogTypeConfig,
  getLogUpstreamAccountLabel,
  getLogUserName,
  getUsageLogSessionKeyInfo,
} from './utils'

test('compaction labels require a native trigger flag or the dedicated endpoint', () => {
  const t = (key: string) => key
  const responses = { request_path: '/v1/responses', cache_tokens: 0 }
  assert.equal(getLogCompactionLabel(null, t), '')
  assert.equal(getLogCompactionLabel(responses, t), '')
  assert.equal(
    getLogCompactionLabel({ ...responses, native_compaction_v2: true }, t),
    'usageLogs.compactionV2'
  )
  assert.equal(
    getLogCompactionLabel({ request_path: '/v1/responses/compact' }, t),
    'usageLogs.compaction'
  )
})

test('the compaction selection filters lists, stats and exports without changing billing type', () => {
  assert.ok(LOG_TYPE_FILTER_VALUES.includes('compaction'))
  for (const isAdmin of [true, false]) {
    const config = {
      page: 2,
      pageSize: 10,
      isAdmin,
      searchParams: { type: ['compaction'], requestClient: 'codex-desktop' },
    }
    const params = buildApiParams(config)
    assert.equal(params.compaction, true)
    assert.equal(params.type, undefined)
    assert.equal(params.request_client, 'codex-desktop')
    assert.equal(buildQueryParams({ ...params }).get('compaction'), 'true')
    for (const value of ['0', '2', '7', '8', '9', '10']) {
      const reset = buildApiParams({
        ...config,
        columnFilters: [{ id: 'type', value: [value] }],
      })
      assert.equal(reset.compaction, undefined)
      assert.equal(reset.type, Number(value))
    }
  }
})

test('log and export labels use the upstream nickname, or the remote ID, and honor masking', () => {
  const account = { id: 42, account_id: 7, name: '  Aurora  ' }
  assert.equal(getLogUpstreamAccountLabel(account, true), 'Aurora')
  assert.equal(
    getLogUpstreamAccountLabel({ ...account, name: ' ' }, true),
    '#7'
  )
  assert.equal(getLogUpstreamAccountLabel(account, false), '••••')
  assert.equal(getLogUpstreamAccountLabel(undefined, true), '')
})

test('logs prefer the nickname and fall back to username, then user ID', () => {
  const user = { user_id: 42, username: 'account' }
  assert.equal(getLogUserName({ ...user, display_name: '  Nick  ' }), 'Nick')
  assert.equal(getLogUserName({ ...user, display_name: '  ' }), 'account')
  assert.equal(getLogUserName(user), 'account')
  assert.equal(getLogUserName({ user_id: 42 }), '#42')
  assert.equal(getLogUserName({ user_id: 0 }), '')
})

test('common logs keep the selected client and only admins can filter by user ID', () => {
  const searchParams = buildSearchParams(
    { userId: 42, username: 'after', requestClient: 'my_app', model: 'test' },
    'common'
  )
  const config = {
    searchParams,
    columnFilters: [{ id: 'username', value: 'before' }],
    page: 1,
    pageSize: 20,
  }
  const admin = buildApiParams({ ...config, isAdmin: true })
  assert.equal(admin.user_id, 42)
  assert.equal(admin.username, undefined)
  assert.equal(admin.request_client, 'my_app')
  assert.equal(admin.model_name, 'test')
  const self = buildApiParams({ ...config, isAdmin: false })
  assert.equal(self.user_id, undefined)
  assert.equal(self.username, undefined)
  assert.equal(self.request_client, 'my_app')
  const reset = buildApiParams({
    page: 1,
    pageSize: 20,
    searchParams: buildSearchParams({ username: 'manual' }, 'common'),
    isAdmin: true,
  })
  assert.equal(reset.username, 'manual')
  assert.equal(reset.user_id, undefined)
  assert.equal(reset.request_client, undefined)
})

test('user summary includes only the selected user and the current local day', () => {
  const start = new Date()
  start.setHours(0, 0, 0, 0)
  const next = new Date(start)
  next.setDate(start.getDate() + 1)
  assert.deepEqual(buildTodayUserStatsParams(42), {
    user_id: 42,
    start_timestamp: start.getTime() / 1000,
    end_timestamp: next.getTime() / 1000 - 1,
  })
})

test('usage log labels distinguish client, stream and unattributed interruptions', () => {
  assert.equal(
    getLogTypeConfig(2, 'user_interrupted').label,
    'usageLogs.userInterrupted'
  )
  assert.equal(
    getLogTypeConfig(5, 'stream_interrupted').label,
    'usageLogs.streamInterrupted'
  )
  assert.equal(
    getLogTypeConfig(5, 'interrupted').label,
    'usageLogs.interrupted'
  )
  assert.equal(getLogTypeConfig(5, 'failed').label, 'Error')
  assert.equal(getLogTypeConfig(2, 'completed').label, 'Consume')
  assert.equal(getLogTypeConfig(8, 'stream_interrupted').color, 'neutral')
  assert.equal(getLogTypeConfig(9, 'rate_limited').label, 'Rate Limited')
})

test('session keys retain the complete value for copying while display stays compact', () => {
  const fullKey = 'session-abcdefghijklmnopqrstuvwxyz'
  const key = getChannelAffinitySessionKey(
    getUsageLogSessionKeyInfo(
      { key_value: fullKey, key_hint: 'sess...wxyz', key_fp: '12345678' },
      { key_hint: 'old-hint', key_fp: '87654321' }
    )
  )
  assert.equal(key, fullKey)
  assert.equal(formatChannelAffinitySessionKey(key), 'sess...wxyz')
})

test('older logs retain their available session hint or fingerprint', () => {
  assert.equal(
    getChannelAffinitySessionKey(
      getUsageLogSessionKeyInfo(undefined, {
        key_hint: 'sess...wxyz',
        key_fp: '12345678',
      })
    ),
    'sess...wxyz'
  )
  assert.equal(
    getChannelAffinitySessionKey({ key_value: '', key_fp: '12345678' }),
    '12345678'
  )
  assert.equal(getChannelAffinitySessionKey(null), '')
})
