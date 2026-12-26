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
import { detectHelperArch, isHelperFile } from './codex-helper'

test('Windows architecture uses client hints first, including a reduced ARM user agent', async () => {
  const browser = {
    platform: 'Win32',
    userAgent: 'Windows NT 10.0; Win64; x64',
  }
  for (const architecture of ['arm', 'arm64', 'aarch64', 'x86', 'x64']) {
    const result = await detectHelperArch({
      ...browser,
      userAgentData: { getHighEntropyValues: async () => ({ architecture }) },
    })
    assert.equal(result, architecture.startsWith('x') ? 'x64' : 'arm64')
  }
  assert.equal(await detectHelperArch(browser), 'x64')
  assert.equal(
    await detectHelperArch({ ...browser, userAgent: 'Windows NT 10.0; ARM64' }),
    'arm64'
  )
  assert.equal(
    await detectHelperArch({
      ...browser,
      platform: 'Win32 aarch64',
      userAgentData: {
        getHighEntropyValues: async () => {
          throw new Error('blocked')
        },
      },
    }),
    'arm64'
  )
})

test('only complete binary EXE responses are offered for download', async () => {
  const file = new Blob(['MZ', new Uint8Array(5000)])
  const type = 'application/octet-stream'
  assert.ok(await isHelperFile(200, type, file))
  assert.ok(!(await isHelperFile(206, type, file)))
  assert.ok(!(await isHelperFile(403, type, file)))
  assert.ok(!(await isHelperFile(200, 'application/json', file)))
  assert.ok(!(await isHelperFile(200, type, new Blob(['{}']))))
  assert.ok(!(await isHelperFile(200, type, new Blob([new Uint8Array(5000)]))))
})
