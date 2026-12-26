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
import axios, { CanceledError, type AxiosRequestConfig } from 'axios'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { expireSession } from './session'

// ============================================================================
// Axios Instance Configuration
// ============================================================================

// Base URL: empty string for same-origin API requests
const baseURL = ''

// Create axios instance with default config
export const api = axios.create({
  baseURL,
  withCredentials: true, // Include cookies in cross-origin requests
  headers: {
    'Cache-Control': 'no-store', // Prevent caching
  },
})

// ============================================================================
// Request Deduplication
// ============================================================================

// Deduplicate concurrent GET requests to the same URL
// Prevents multiple identical requests from being sent simultaneously
const inFlightGet = new Map<string, Promise<unknown>>()
const originalGet = api.get.bind(api)

api.get = ((url: string, config: AxiosRequestConfig = {}) => {
  const disableDuplicate = (config as unknown as Record<string, unknown>)
    ?.disableDuplicate
  if (disableDuplicate || config.signal) return originalGet(url, config)

  const key = JSON.stringify([
    useAuthStore.getState().auth.epoch,
    getUserId(),
    url,
    config.params instanceof URLSearchParams
      ? config.params.toString()
      : config.params,
    config.responseType,
  ])

  // Return existing in-flight request if available
  if (inFlightGet.has(key)) return inFlightGet.get(key)!

  // Create new request and clean up after completion
  const req = originalGet(url, config).finally(() => inFlightGet.delete(key))
  inFlightGet.set(key, req)
  return req
}) as typeof api.get

// ============================================================================
// Response Interceptor
// ============================================================================

type SessionRequest = AxiosRequestConfig & { sessionEpoch?: number }

function isStale(config: SessionRequest | undefined) {
  return (
    config?.sessionEpoch !== undefined &&
    config.sessionEpoch !== useAuthStore.getState().auth.epoch
  )
}

// Handle business logic errors and HTTP errors globally
api.interceptors.response.use(
  (response) => {
    if (isStale(response.config)) throw new CanceledError()
    const skipBusiness = (response.config as unknown as Record<string, unknown>)
      ?.skipBusinessError

    // Unified business response format: { success, message, data }
    if (
      !skipBusiness &&
      response &&
      response.data &&
      typeof response.data.success === 'boolean'
    ) {
      if (!response.data.success) {
        // Show error toast for business failures
        const msg = response.data.message || 'Request failed'
        toast.error(msg)
      }
    }
    return response
  },
  (error) => {
    if (isStale(error?.config)) return Promise.reject(new CanceledError())
    if (axios.isCancel(error)) return Promise.reject(error)
    const skip = error?.config?.skipErrorHandler
    if (!skip) {
      if (error?.response?.status === 401) {
        expireSession()
      } else if (!error?.config?.skipRequestToast) {
        // Other errors: show error message from response or default
        const msg =
          error?.response?.data?.message || error?.message || 'Request error'
        toast.error(msg)
      }
    }
    return Promise.reject(error)
  }
)

// ============================================================================
// Common Headers Utility
// ============================================================================

/**
 * Get user ID from localStorage
 */
function getUserId(): string | null {
  try {
    const user = useAuthStore.getState().auth.user
    if (user) return String(user.id)
    if (typeof window !== 'undefined') {
      return window.localStorage.getItem('uid')
    }
  } catch {
    /* empty */
  }
  return null
}

/**
 * Get common request headers (for both axios and SSE requests)
 */
export function getCommonHeaders(): Record<string, string> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
  }

  const uid = getUserId()
  if (uid) {
    headers['New-Api-User'] = uid
  }

  return headers
}

// ============================================================================
// Request Interceptor
// ============================================================================

// Attach user ID header for all requests
api.interceptors.request.use(
  (config) => {
    const { epoch } = useAuthStore.getState().auth
    ;(config as SessionRequest).sessionEpoch = epoch
    const uid = getUserId()
    if (uid) {
      // Custom header for user identification
      ;(config.headers as Record<string, string>)['New-Api-User'] = uid
    }
    return config
  },
  undefined,
  { synchronous: true }
)

// ============================================================================
// Common API Functions
// ============================================================================

// ----------------------------------------------------------------------------
// User APIs
// ----------------------------------------------------------------------------

// Get current user info
export async function getSelf(signal?: AbortSignal) {
  const res = await api.get('/api/user/self', {
    signal,
    // Guards and login handle their own redirects. Active observers use the session interceptor.
    skipErrorHandler: !signal,
    skipRequestToast: true,
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

// Get user available models
export async function getUserModels(): Promise<{
  success: boolean
  message?: string
  data?: string[]
}> {
  const res = await api.get('/api/user/models')
  return res.data
}

// Get user groups with descriptions and ratios
export type TimedRatioSnapshot = {
  original_ratio: number
  ratio: number
  start: number
  end: number
  remark: string
}

export type GroupCombinationMemberInfo = {
  group: string
  ratio: number
  timed_ratio?: TimedRatioSnapshot
}

export async function getUserGroups(): Promise<{
  success: boolean
  message?: string
  data?: Record<
    string,
    {
      label?: string
      desc: string
      ratio: number | string
      timed_ratio?: TimedRatioSnapshot
      is_auto_group?: boolean
      auto_group_type?: string
      models?: string[]
      is_combination_group?: boolean
      combination_members?: GroupCombinationMemberInfo[]
      ratio_range?: GroupRatioRange
    }
  >
  groups?: Array<{
    name: string
    label?: string
    desc: string
    ratio: number | string
    timed_ratio?: TimedRatioSnapshot
    is_auto_group?: boolean
    auto_group_type?: string
    models?: string[]
    is_combination_group?: boolean
    combination_members?: GroupCombinationMemberInfo[]
    ratio_range?: GroupRatioRange
  }>
}> {
  const res = await api.get('/api/user/self/groups')
  return res.data
}

export async function getUserGroupsWithModels(): ReturnType<
  typeof getUserGroups
> {
  const res = await api.get('/api/user/self/groups', {
    params: { include_models: true },
  })
  return res.data
}

export type GroupRatioRange = {
  min: number
  max: number
  min_inclusive: boolean
  max_inclusive: boolean
  display: string
}

// ----------------------------------------------------------------------------
// System APIs
// ----------------------------------------------------------------------------

// Get system status
export async function getStatus() {
  const res = await api.get('/api/status')
  if (!res.data?.success || !res.data.data)
    throw new Error(res.data?.message || 'Failed to fetch status')
  return res.data.data as Record<string, unknown>
}

// Get system notice
export async function getNotice(): Promise<{
  success: boolean
  message?: string
  data?: string
}> {
  const res = await api.get('/api/notice')
  return res.data
}

// ----------------------------------------------------------------------------
// 2FA Management APIs
// ----------------------------------------------------------------------------

// Get 2FA status
export async function get2FAStatus() {
  const res = await api.get('/api/user/2fa/status')
  return res.data
}

// Setup 2FA
export async function setup2FA() {
  const res = await api.post('/api/user/2fa/setup')
  return res.data
}

// Enable 2FA with verification code
export async function enable2FA(code: string) {
  const res = await api.post('/api/user/2fa/enable', { code })
  return res.data
}

// Disable 2FA with verification code
export async function disable2FA(code: string) {
  const res = await api.post('/api/user/2fa/disable', { code })
  return res.data
}

// Regenerate 2FA backup codes
export async function regenerate2FABackupCodes(code: string) {
  const res = await api.post('/api/user/2fa/backup_codes', { code })
  return res.data
}
