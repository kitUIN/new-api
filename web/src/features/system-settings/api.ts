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
import type {
  ChannelRouteStep,
  GroupRouteStep,
  RouteDecision,
} from '@/features/usage-logs/types'
import type {
  ApplySystemUpdateRequest,
  ChannelGroupBindingsResponse,
  DeleteLogsResponse,
  FetchUpstreamRatiosRequest,
  GroupChannelOption,
  GroupChannelOverride,
  GroupCombinationCircuitBreakersResponse,
  GroupQuerySourcesResponse,
  ResetGroupCombinationCircuitBreakerResponse,
  SystemOptionsResponse,
  SystemUpdateResponse,
  UpdateOptionRequest,
  UpdateOptionResponse,
  UpstreamChannelsResponse,
  UpstreamRatiosResponse,
} from './types'

export async function getSystemOptions() {
  const res = await api.get<SystemOptionsResponse>('/api/option/')
  return res.data
}

export async function updateSystemOption(request: UpdateOptionRequest) {
  const res = await api.put<UpdateOptionResponse>('/api/option/', request, {
    skipBusinessError: true,
    skipRequestToast: true,
  } as Record<string, unknown>)
  if (!res.data?.success)
    throw new Error(res.data?.message || 'Failed to update setting')
  return res.data
}

export async function checkSystemUpdate(repository: string) {
  const res = await api.get<SystemUpdateResponse>('/api/system/update', {
    params: { repository },
    skipBusinessError: true,
    skipErrorHandler: true,
  } as Record<string, unknown>)
  return res.data
}

export async function applySystemUpdate(request: ApplySystemUpdateRequest) {
  const res = await api.post<SystemUpdateResponse>(
    '/api/system/update',
    request,
    {
      skipBusinessError: true,
      skipErrorHandler: true,
    } as Record<string, unknown>
  )
  return res.data
}

export async function deleteLogsBefore(targetTimestamp: number) {
  const res = await api.delete<DeleteLogsResponse>('/api/log/', {
    params: { target_timestamp: targetTimestamp },
  })
  return res.data
}

export async function resetModelRatios() {
  const res = await api.post<UpdateOptionResponse>(
    '/api/option/rest_model_ratio'
  )
  return res.data
}

export async function getGroupCombinationCircuitBreakers() {
  const res = await api.get<GroupCombinationCircuitBreakersResponse>(
    '/api/option/group_combination_circuit_breakers'
  )
  return res.data
}

export async function resetGroupCombinationCircuitBreaker(group: string) {
  const res = await api.post<ResetGroupCombinationCircuitBreakerResponse>(
    '/api/option/group_combination_circuit_breakers/reset',
    { group }
  )
  return res.data
}

export async function getUpstreamChannels() {
  const res = await api.get<UpstreamChannelsResponse>(
    '/api/ratio_sync/channels'
  )
  return res.data
}

export async function fetchUpstreamRatios(request: FetchUpstreamRatiosRequest) {
  const res = await api.post<UpstreamRatiosResponse>(
    '/api/ratio_sync/fetch',
    request
  )
  return res.data
}

export async function getGroupQuerySources() {
  const res = await api.get<GroupQuerySourcesResponse>(
    '/api/channel/group_query_sources'
  )
  return res.data
}

export async function getChannelGroupBindings() {
  const res = await api.get<ChannelGroupBindingsResponse>(
    '/api/channel/group_bindings'
  )
  if (!res.data.success) throw new Error(res.data.message)
  return res.data
}

export async function getGroupChannelOptions() {
  const res = await api.get<{
    success: boolean
    message?: string
    data: GroupChannelOption[]
  }>('/api/channel/group_options')
  if (!res.data.success) throw new Error(res.data.message)
  return res.data.data
}

export async function setGroupChannels(
  group: string,
  channels: Array<{ id: number; overrides: GroupChannelOverride }>
) {
  const res = await api.put<{ success: boolean; message?: string }>(
    '/api/channel/group_bindings',
    {
      group,
      channel_ids: channels.map((channel) => channel.id),
      overrides: Object.fromEntries(
        channels.map((channel) => [channel.id, channel.overrides])
      ),
    }
  )
  if (!res.data.success) throw new Error(res.data.message)
}

interface RoutePreviewResponse {
  success: boolean
  message?: string
  data?: {
    route: { model: string; decision: RouteDecision }
    group_route?: GroupRouteStep[]
    channel_route?: ChannelRouteStep[]
    ratio?: { GroupRatio: number }
  }
}

export async function previewRoute(input: {
  token_id: number
  model: string
  client: string
  session_id?: string
}) {
  const res = await api.post<RoutePreviewResponse>(
    '/api/option/routing/preview',
    input,
    { skipBusinessError: true } as Record<string, unknown>
  )
  return res.data
}
