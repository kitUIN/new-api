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
import type { QueryClient } from '@tanstack/react-query'
import i18next from 'i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'

export const currentUserKey = (id: number | undefined) =>
  ['current-user', id] as const

export function observeSession(client: QueryClient, onSignOut: () => void) {
  return useAuthStore.subscribe(({ auth }, previous) => {
    if (auth.epoch === previous.auth.epoch) return
    // Removing a query also cancels any in-flight fetch. Public status is shared.
    client.removeQueries({
      predicate: (query) => query.queryKey[0] !== 'status',
    })
    client.getMutationCache().clear()
    if (previous.auth.user && !auth.user) onSignOut()
  })
}

export function expireSession() {
  const { auth } = useAuthStore.getState()
  if (!auth.user) return
  auth.reset()
  toast.error(i18next.t('Session expired!'))
}
