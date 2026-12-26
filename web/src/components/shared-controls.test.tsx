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
import type { ReactElement } from 'react'
import { createInstance } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import { matchesOption } from '@/lib/select-options'
import { CopyButton } from './copy-button'
import { OptionCombobox } from './option-combobox'
import { SearchInput } from './search-input'
import { TagInput } from './tag-input'

async function render(control: ReactElement) {
  const i18n = createInstance()
  await i18n.init({ lng: 'en', resources: { en: { translation: {} } } })
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>{control}</I18nextProvider>
  )
}

test('selection searches the stored value and display label, including when they differ', async () => {
  const option = {
    value: 'wxpay',
    label: 'WeChat Pay',
    icon: <span>payment-icon</span>,
  }
  assert.ok(matchesOption(option.value, option.label, ' WXP '))
  assert.ok(matchesOption(option.value, option.label, 'chat'))
  assert.ok(!matchesOption(option.value, option.label, 'cash'))
  const selected = await render(
    <OptionCombobox
      id='method'
      options={[option]}
      value='wxpay'
      onValueChange={() => {}}
    />
  )
  assert.match(selected, /<input[^>]+id="method"[^>]+value="WeChat Pay"/)
  assert.match(selected, /payment-icon/)
  const custom = await render(
    <OptionCombobox
      id='model'
      allowCustomValue
      options={[]}
      value='my-model'
      onValueChange={() => {}}
    />
  )
  assert.match(custom, /<input[^>]+id="model"[^>]+value="my-model"/)
})

test('shared search and copy buttons have accessible names and cannot submit the enclosing form', async () => {
  const html = await render(
    <form>
      <SearchInput
        value='abc'
        placeholder='Search models'
        onChange={() => {}}
        onClear={() => {}}
      />
      <CopyButton value='https://example.invalid'>Copy Link</CopyButton>
      <CopyButton value='' />
    </form>
  )
  assert.match(html, /type="search"[^>]+aria-label="Search models"/)
  assert.match(html, /aria-label="Clear search"/)
  assert.match(html, /aria-label="Copy Link"/)
  assert.match(html, /<button[^>]+disabled=""[^>]*>/)
  assert.equal(html.match(/<button[^>]+type="button"/g)?.length, 3)
})

test('tag inputs preserve the field identity and hide removal actions when disabled', async () => {
  const props = { id: 'tags', value: ['alpha', 'beta'], onChange: () => {} }
  const enabled = await render(<TagInput {...props} />)
  assert.match(enabled, /id="tags"/)
  assert.match(enabled, /aria-label="Remove alpha"/)
  assert.match(enabled, /aria-label="Remove beta"/)
  const disabled = await render(<TagInput {...props} disabled />)
  assert.doesNotMatch(disabled, /aria-label="Remove /)
  assert.match(disabled, /alpha/)
})
