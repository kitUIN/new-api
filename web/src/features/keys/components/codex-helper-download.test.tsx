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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import zh from '@/i18n/locales/zh.json'
import { createInstance } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import { QuickSetupDownload } from './codex-helper-download'

test('both guide layouts expose a single direct download only when enabled', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'zh', resources: { zh } })
  const client = new QueryClient()
  const render = (compact: boolean) =>
    renderToStaticMarkup(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <QuickSetupDownload compact={compact} />
        </I18nextProvider>
      </QueryClientProvider>
    )
  const config = { url: 'https://example.org/v1', model: 'test-model' }
  for (const compact of [false, true]) {
    for (const codex_helper of [
      null,
      config,
      { ...config, quick_setup: false },
    ]) {
      client.setQueryData(['status'], { codex_helper })
      assert.equal(render(compact), '')
    }
    client.setQueryData(['status'], {
      codex_helper: { ...config, quick_setup: true },
    })
    const html = render(compact)
    assert.equal(html.match(/<button/g)?.length, 1)
    assert.match(html, /一键傻瓜包/)
    assert.match(html, /每次下载 Windows 专属安装包都会新建一个 API 密钥/)
    assert.doesNotMatch(html, /aria-haspopup|<dialog|<select|type="radio"/)
    if (!compact) assert.match(html, /test-model/)
  }
  client.clear()
})
