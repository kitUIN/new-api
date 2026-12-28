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
import type { CCSwitchPreferences } from '@/lib/cc-switch'

const USAGE_SCRIPT =
  'KHsKICByZXF1ZXN0OiB7CiAgICB1cmw6ICJ7e2Jhc2VVcmx9fS9hcGkvdXNlci9zZWxmIiwKICAgIG1ldGhvZDogIkdFVCIsCiAgICBoZWFkZXJzOiB7CiAgICAgICJDb250ZW50LVR5cGUiOiAiYXBwbGljYXRpb24vanNvbiIsCiAgICAgICJBdXRob3JpemF0aW9uIjogIkJlYXJlciB7e2FjY2Vzc1Rva2VufX0iLAogICAgICAiTmV3LUFwaS1Vc2VyIjogInt7dXNlcklkfX0iCiAgICB9LAogIH0sCiAgZXh0cmFjdG9yOiBmdW5jdGlvbiAocmVzcG9uc2UpIHsKICAgIGlmIChyZXNwb25zZS5zdWNjZXNzICYmIHJlc3BvbnNlLmRhdGEpIHsKICAgICAgcmV0dXJuIHsKICAgICAgICBwbGFuTmFtZTogcmVzcG9uc2UuZGF0YS5ncm91cCB8fCAi6buY6K6k5aWX6aSQIiwKICAgICAgICByZW1haW5pbmc6IHJlc3BvbnNlLmRhdGEucXVvdGEgLyA1MDAwMDAsCiAgICAgICAgdXNlZDogcmVzcG9uc2UuZGF0YS51c2VkX3F1b3RhIC8gNTAwMDAwLAogICAgICAgIHRvdGFsOiAocmVzcG9uc2UuZGF0YS5xdW90YSArIHJlc3BvbnNlLmRhdGEudXNlZF9xdW90YSkgLyA1MDAwMDAsCiAgICAgICAgdW5pdDogIlVTRCIsCiAgICAgIH07CiAgICB9CiAgICByZXR1cm4gewogICAgICBpc1ZhbGlkOiBmYWxzZSwKICAgICAgaW52YWxpZE1lc3NhZ2U6IHJlc3BvbnNlLm1lc3NhZ2UgfHwgIuafpeivouWksei0pSIKICAgIH07CiAgfSwKfSk'
const USAGE_AUTO_INTERVAL_MINUTES = 30

// The model and credentials are URL parameters. Only validated, ASCII settings
// go into TOML. Codex uses the provider name to enable remote compaction.
function codexConfig(prefs: CCSwitchPreferences): string {
  const lines = [
    'model_provider = "custom"',
    'model_reasoning_effort = ' + JSON.stringify(prefs.reasoning_effort),
  ]
  if (prefs.context_window != null)
    lines.push('model_context_window = ' + prefs.context_window)
  if (prefs.auto_compact_token_limit != null)
    lines.push(
      'model_auto_compact_token_limit = ' + prefs.auto_compact_token_limit
    )
  return [
    ...lines,
    '',
    '[model_providers.custom]',
    'name = "OpenAI"',
    'wire_api = "responses"',
    'supports_websockets = ' + prefs.websocket,
  ].join('\n')
}

export function buildCCSwitchURL(
  app: string,
  name: string,
  models: Record<string, string>,
  apiKey: string,
  accessToken: string,
  userId: number,
  baseUrl: string,
  codex?: CCSwitchPreferences
): string {
  const address = baseUrl.trim().replace(/\/+$/, '')
  const serverAddress = app === 'codex' ? address.replace(/\/v1$/, '') : address
  const endpoint = app === 'codex' ? serverAddress + '/v1' : serverAddress
  const params = new URLSearchParams()
  params.set('resource', 'provider')
  params.set('app', app)
  params.set('name', name)
  params.set('endpoint', endpoint)
  params.set('apiKey', apiKey)
  for (const [k, v] of Object.entries(models)) {
    if (v) params.set(k, v)
  }
  if (app === 'codex' && codex) {
    params.set('model', codex.model)
    params.set('configFormat', 'toml')
    params.set('config', btoa(codexConfig(codex)))
  }
  params.set('homepage', serverAddress)
  params.set('enabled', 'true')
  params.set('usageEnabled', 'true')
  params.set('usageApiKey', apiKey)
  params.set('usageAccessToken', accessToken)
  params.set('usageBaseUrl', serverAddress)
  params.set('usageUserId', String(userId))
  params.set('usageScript', USAGE_SCRIPT)
  params.set('usageAutoInterval', String(USAGE_AUTO_INTERVAL_MINUTES))
  return `ccswitch://v1/import?${params.toString()}`
}
