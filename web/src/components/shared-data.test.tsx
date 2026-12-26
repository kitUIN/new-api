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
import zh from '@/i18n/locales/zh.json'
import { createInstance } from 'i18next'
import { Trash2 } from 'lucide-react'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import { formatUserLabel } from '@/lib/user-identity'
import { CompactPagination } from './compact-pagination'
import { TableActionButton } from './data-table/action-button'
import { UserAvatar, UserIdentity } from './user-identity'

test('compact pagination translates controls and respects boundaries and loading', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  const render = (page: number, disabled = false) =>
    renderToStaticMarkup(
      <I18nextProvider i18n={i18n}>
        <CompactPagination
          page={page}
          pageCount={3}
          disabled={disabled}
          onPageChange={() => {}}
        />
      </I18nextProvider>
    )
  const states = (html: string) =>
    [...html.matchAll(/<button [^>]*>/g)].map(([tag]) =>
      tag.includes(' disabled=')
    )
  const first = render(1)
  assert.ok(first.includes('aria-label="上一页"'))
  assert.ok(first.includes('aria-label="下一页"'))
  assert.ok(first.includes('1 / 3'))
  assert.deepEqual(states(first), [true, false])
  assert.deepEqual(states(render(2)), [false, false])
  assert.deepEqual(states(render(3)), [false, true])
  assert.deepEqual(states(render(2, true)), [true, true])
})

test('user identity uses the same name and secondary identifiers in filters and lists', () => {
  const user = { displayName: ' Nick ', username: 'sample', userId: 128 }
  const html = renderToStaticMarkup(<UserIdentity {...user} />)
  assert.ok(html.includes('>Nick<'))
  assert.ok(html.includes('>sample / #128<'))
  assert.equal(
    formatUserLabel(user.displayName, user.username, user.userId),
    'Nick (sample / #128)'
  )
  assert.equal(formatUserLabel('sample', 'sample', 128), 'sample (#128)')
  assert.equal(formatUserLabel('', 'sample', 128), 'sample (#128)')
  assert.equal(formatUserLabel('', '', 128), '#128')
})

test('masked log avatars expose no initials, color fingerprint, image or QQ identifier', () => {
  const html = renderToStaticMarkup(
    <UserAvatar
      displayName='Private'
      qqId='87654321'
      src='https://example.com/private'
      masked
    />
  )
  assert.ok(html.includes('>•<'))
  assert.doesNotMatch(
    html,
    /87654321|Private|example\.com|>P<|background-color|<img/
  )
})

test('pending shared actions stay labelled and disabled', () => {
  const html = renderToStaticMarkup(
    <TableActionButton
      label='Remove'
      icon={Trash2}
      loading
      onClick={() => {}}
    />
  )
  assert.ok(html.includes('aria-label="Remove"'))
  assert.ok(html.includes('aria-busy="true"'))
  assert.ok(html.includes(' disabled='))
})
