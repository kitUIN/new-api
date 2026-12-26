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
import { api } from '@/lib/api'
import {
  splitModels,
  type AccountInput,
  type AccountChannelInput,
} from './openai-input'
import type { UsageAccount } from './types'

const path = '/api/upstream-accounts/openai'
export const openAIAccountsKey = ['upstream-accounts', 'openai'] as const
export const openAIWindowStatsKey = [
  'upstream-accounts',
  'openai-window-stats',
] as const
export type ResetConfig = {
  version: number
  five_hour: number
  seven_day: number
  scheduled_at: number
}
export type ResetResult = {
  result:
    | 'success'
    | 'refresh_failed'
    | 'no_credit'
    | 'query_failed'
    | 'incomplete'
    | 'unknown'
    | 'missed'
  windows: number
}
type AccountUsage = Record<string, unknown> & {
  rate_limit_reset_credits?: {
    available_count: number
    expires_at: number[]
    targeted: boolean
  } | null
  balance?: string | null
}
export type OpenAIChannelSummary = {
  id: number
  name: string
  status?: number
  concurrency_used?: number | null
  concurrency_limit?: number
}

export type LocalAccount = {
  id: number
  name: string
  email: string
  account_id: string
  user_id: string
  plan_type: string
  subscription_expires_at: string
  expires_at: number
  has_proxy: boolean
  proxy_id: number
  refresh_failed: boolean
  disable_training: boolean
  privacy_mode: string
  retry_after: number
  limited_until: number
  quota_percent?: number
  new_session_percent?: number
  new_sessions_blocked_until?: number
  concurrency_limit: number | null
  reauth_required: boolean
  groups: string[]
  usage?: UsageAccount['usage']
  fetched_at?: number
  updated_at?: number
  reset: ResetConfig & {
    result: ResetResult['result'] | ''
    windows: number
    last_at: number
    busy_until: number
    auto_hold: boolean
    source: 'manual' | 'auto' | 'scheduled' | ''
    snapshot?: { expires_at: number[]; balance?: string; fetched_at: number }
  }
  channels: OpenAIChannelSummary[] | null
}
type Inventory = { accounts: LocalAccount[]; codex_models: string[] }
type Result<T> = { success: boolean; message?: string; data: T }

function unwrap<T>(res: Result<T>) {
  if (!res.success) throw new Error(res.message || 'Request failed')
  return res.data
}
export async function getLocalAccounts() {
  const response = await api.get<Result<Inventory>>(path, {
    params: { include_stats: false },
  })
  return unwrap(response.data)
}
export async function getLocalWindowStats() {
  const response = await api.get<Result<Record<number, UsageAccount['usage']>>>(
    path + '/window-stats'
  )
  return unwrap(response.data)
}
export async function startAuthorization() {
  return unwrap(
    (await api.post<Result<{ authorize_url: string }>>(path + '/oauth/start'))
      .data
  )
}
export async function saveAccount(input: AccountInput, id?: number) {
  const config = { skipBusinessError: true, timeout: 45000 }
  const res = await api.post<Result<{ id: number }>>(
    path + '/oauth/complete',
    {
      ...input,
      id,
      proxy_id: input.proxy_id === -1 ? undefined : input.proxy_id,
    },
    config
  )
  return unwrap(res.data)
}
export async function createChannel(id: number, input: AccountChannelInput) {
  const res = await api.post<Result<{ id: number }>>(`${path}/${id}/channels`, {
    ...input,
    models: splitModels(input.models),
  })
  return unwrap(res.data)
}
export async function removeAccount(id: number) {
  unwrap((await api.delete<Result<null>>(`${path}/${id}`)).data)
}
export async function renewAccount(id: number) {
  unwrap((await api.post<Result<null>>(`${path}/${id}/refresh`)).data)
}
export async function accountUsage(id: number) {
  const response = await api.get<Result<AccountUsage>>(`${path}/${id}/usage`, {
    timeout: 75000,
  })
  unwrap(response.data)
  return response.data
}

export async function fetchAccountModels(id: number): Promise<string[]> {
  const response = await api.get<Result<string[]>>(`${path}/${id}/models`, {
    timeout: 30000,
  })
  return unwrap(response.data)
}

export async function redeemResetCredit(id: number, version: number) {
  const response = await api.post<Result<ResetResult>>(
    `${path}/${id}/reset`,
    { version, confirm: true },
    { timeout: 150000 }
  )
  return unwrap(response.data)
}

export async function configureAccountQuota(
  id: number,
  config: {
    quota_percent: number
    new_session_percent: number
  }
) {
  unwrap((await api.put<Result<null>>(`${path}/${id}/quota`, config)).data)
}

export async function saveResetConfig(id: number, config: ResetConfig) {
  unwrap((await api.put<Result<null>>(`${path}/${id}/reset`, config)).data)
}

export async function setOpenAIUsageGroups(id: number, groups: string[]) {
  unwrap((await api.put<Result<null>>(`${path}/${id}/groups`, { groups })).data)
}

const proxyPath = '/api/upstream-accounts/proxies'
export const proxiesKey = ['upstream-accounts', 'proxies'] as const
export const proxyProbeKey = (id: number) =>
  ['upstream-accounts', 'proxy-probe', id] as const
export function initialProxyID(account?: LocalAccount) {
  if (!account?.has_proxy) return 0
  return account.proxy_id || -1
}
export type UpstreamProxy = {
  id: number
  name: string
  enabled: boolean
  endpoint: string
  authenticated: boolean
  accounts: number
}
export type ProxyProbeKind = 'latency' | 'gpt'
type ProxyProbeResult = {
  ok: boolean
  latency_ms: number
  status_code?: number
  timeout?: boolean
}
export type ProxyInput = { name: string; url: string }

export async function listProxies() {
  return unwrap((await api.get<Result<UpstreamProxy[]>>(proxyPath)).data)
}
export async function setProxyEnabled(id: number, enabled: boolean) {
  const res = await api.put<Result<null>>(`${proxyPath}/${id}/enabled`, {
    enabled,
  })
  unwrap(res.data)
}
export async function probeProxy(id: number, kind: ProxyProbeKind) {
  const res = await api.post<Result<ProxyProbeResult>>(
    `${proxyPath}/${id}/test/${kind}`,
    null,
    { timeout: 15000 }
  )
  return unwrap(res.data)
}
export async function saveProxies(items: ProxyInput[], id?: number) {
  const response = id
    ? await api.put<Result<null>>(proxyPath + '/' + id, items[0])
    : await api.post<Result<null>>(proxyPath, { items })
  unwrap(response.data)
}
export async function deleteProxy(id: number) {
  unwrap((await api.delete<Result<null>>(proxyPath + '/' + id)).data)
}
export async function setAccountProxy(
  id: number,
  proxyId: number,
  proxy: string
) {
  unwrap(
    (
      await api.put<Result<null>>(path + '/' + id + '/proxy', {
        proxy_id: Math.max(0, proxyId),
        proxy,
      })
    ).data
  )
}

export async function setAccountConcurrency(id: number, limit: number) {
  unwrap(
    (
      await api.put<Result<null>>(`${path}/${id}/concurrency`, {
        concurrency_limit: limit,
      })
    ).data
  )
}
