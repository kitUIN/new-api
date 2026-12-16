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
import type { UsageAccount, UsageProvider, UsageProviderInput } from './types'

type Response<T> = { success: boolean; message?: string; data: T }
function unwrap<T>(response: Response<T>): T {
  if (!response.success) throw new Error(response.message || 'Request failed')
  return response.data
}

export async function getUpstreamUsage(): Promise<UsageProvider[]> {
  return unwrap(
    (await api.get<Response<UsageProvider[]>>('/api/upstream-usage')).data
  )
}

async function fetchGroupUpstreamUsage(path: string) {
  const response = await api.get<Response<Record<string, UsageAccount[]>>>(path)
  return unwrap(response.data)
}

export function getGroupUpstreamUsage() {
  return fetchGroupUpstreamUsage('/api/perf-metrics/upstream-usage')
}

export function getUserGroupUpstreamUsage() {
  return fetchGroupUpstreamUsage('/api/user/group-upstream-usage')
}

export function getAdminGroupUpstreamUsage() {
  return fetchGroupUpstreamUsage('/api/upstream-usage/groups')
}

export async function saveUpstreamUsage(
  id: number | undefined,
  input: UsageProviderInput
): Promise<{ id: number }> {
  const path = id ? `/api/upstream-usage/${id}` : '/api/upstream-usage'
  const response = id
    ? await api.put<Response<{ id: number }>>(path, input)
    : await api.post<Response<{ id: number }>>(path, input)
  return unwrap(response.data)
}

export async function setUpstreamAccountGroups(
  providerId: number,
  localId: number,
  groups: string[]
): Promise<void> {
  const response = await api.put<Response<null>>(
    `/api/upstream-usage/${providerId}/accounts/${localId}/groups`,
    { groups }
  )
  unwrap(response.data)
}

export async function deleteUpstreamUsage(id: number): Promise<void> {
  unwrap((await api.delete<Response<null>>(`/api/upstream-usage/${id}`)).data)
}

export async function refreshUpstreamUsage(
  id: number
): Promise<UsageProvider[]> {
  return unwrap(
    (
      await api.post<Response<UsageProvider[]>>(
        `/api/upstream-usage/${id}/refresh`,
        {},
        { timeout: 0 }
      )
    ).data
  )
}
