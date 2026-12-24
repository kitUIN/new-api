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

export const SESSION_PAGE_SIZE = 20
export const SESSION_BATCH_LIMIT = 100

export interface RelaySession {
  id: string
  user_id: number
  username: string
  display_name?: string
  token_id: number
  token_name: string
  session_key: string
  source: string
  model_name: string
  requested_group: string
  last_group: string
  channel_id?: number
  channel_name?: string
  channel_status?: number
  override_group: string
  created_at: number
  last_seen_at: number
}

interface ApiResponse<T> {
  success: boolean
  message?: string
  data: T
}

export async function getRelaySessions(params: {
  isAdmin: boolean
  page: number
  search: string
  includeLocked: boolean
  lockedOnly?: boolean
}) {
  const path = params.isAdmin ? '/api/log/sessions' : '/api/log/self/sessions'
  const lockedOnly = params.isAdmin && params.lockedOnly
  const response = await api.get<
    ApiResponse<{ items: RelaySession[]; total: number }>
  >(path, {
    params: {
      p: params.page,
      page_size: lockedOnly ? SESSION_BATCH_LIMIT : SESSION_PAGE_SIZE,
      search: params.search,
      include_locked: params.isAdmin && params.includeLocked,
      locked_only: lockedOnly,
    },
  })
  if (!response.data.success) throw new Error(response.data.message)
  return response.data.data
}

export interface SessionRouteOption {
  group: string
  channels: { id: number; name: string }[]
}

export function sessionSelection(sessions: RelaySession[]) {
  return sessions.map(
    ({
      id,
      created_at,
      channel_id,
      last_group,
      override_group,
      model_name,
    }) => ({
      id,
      created_at,
      channel_id,
      last_group,
      override_group,
      model_name,
    })
  )
}

export async function getSessionChannelOptions(
  sessions: ReturnType<typeof sessionSelection>
) {
  const response = await api.post<ApiResponse<SessionRouteOption[]>>(
    '/api/log/sessions/channel-options',
    { sessions }
  )
  if (!response.data.success) throw new Error(response.data.message)
  return response.data.data
}

export async function updateSessionChannels(
  sessions: RelaySession[],
  group: string,
  channelId: number
) {
  const response = await api.put<ApiResponse<null>>(
    '/api/log/sessions/channels',
    {
      sessions: sessionSelection(sessions),
      group,
      channel_id: channelId,
    }
  )
  if (!response.data.success) throw new Error(response.data.message)
}

export async function getRelaySessionGroups(id: string) {
  const response = await api.get<ApiResponse<string[]>>(
    `/api/log/sessions/${id}/groups`
  )
  if (!response.data.success) throw new Error(response.data.message)
  return response.data.data
}

export async function updateRelaySessionGroup(id: string, group: string) {
  const response = await api.put<ApiResponse<null>>(
    `/api/log/sessions/${id}/group`,
    { group }
  )
  if (!response.data.success) throw new Error(response.data.message)
}
