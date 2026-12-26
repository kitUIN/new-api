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
import { create } from 'zustand'

export type UserPermissions = {
  sidebar_settings?: boolean
  sidebar_modules?: Record<string, unknown>
}

export interface AuthUser {
  id: number
  username: string
  display_name?: string
  email?: string
  role: number
  status?: number
  group?: string
  quota?: number
  used_quota?: number
  request_count?: number
  aff_code?: string
  aff_count?: number
  aff_quota?: number
  aff_history_quota?: number
  inviter_id?: number
  github_id?: string
  oidc_id?: string
  wechat_id?: string
  qq_id?: string
  telegram_id?: string
  linux_do_id?: string
  setting?: Record<string, unknown> | string
  stripe_customer?: string
  sidebar_modules?: string
  permissions?: UserPermissions
}

interface AuthState {
  auth: {
    user: AuthUser | null
    // Never persist verification or reuse a request from another session.
    verified: boolean
    epoch: number
    setUser: (user: AuthUser | null, verified?: boolean) => void
    reset: () => void
  }
}

function restoreUser(): AuthUser | null {
  try {
    if (typeof window === 'undefined') return null
    const saved = window.localStorage.getItem('user')
    const user = saved ? JSON.parse(saved) : null
    return user?.id ? user : null
  } catch {
    return null
  }
}

function persistUser(user: AuthUser | null) {
  if (typeof window === 'undefined') return
  try {
    if (user) {
      window.localStorage.setItem('uid', String(user.id))
      window.localStorage.setItem('user', JSON.stringify(user))
    } else {
      window.localStorage.removeItem('uid')
      window.localStorage.removeItem('user')
    }
  } catch {
    // Storage may be unavailable. Always transition the in-memory session.
  }
}

export const useAuthStore = create<AuthState>()((set) => {
  function setUser(user: AuthUser | null, verified?: boolean) {
    persistUser(user)
    set(({ auth }) => {
      const changed =
        !user || user.id !== auth.user?.id || user.role !== auth.user?.role
      return {
        auth: {
          ...auth,
          user,
          epoch: changed ? auth.epoch + 1 : auth.epoch,
          verified: !!user && (verified ?? (!changed && auth.verified)),
        },
      }
    })
  }

  return {
    auth: {
      user: restoreUser(),
      epoch: 0,
      verified: false,
      setUser,
      reset: () => setUser(null),
    },
  }
})
