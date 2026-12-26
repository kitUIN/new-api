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
import { useQuery } from '@tanstack/react-query'
import { useAuthStore, type AuthUser } from '@/stores/auth-store'
import { getSelf } from '@/lib/api'
import { USER_BALANCE_REFRESH_INTERVAL_MS } from '@/lib/polling'
import { currentUserKey } from '@/lib/session'
import type { UserWalletData } from '@/features/wallet/types'

export function useCurrentUser() {
  const userId = useAuthStore((state) => state.auth.user?.id)
  return useQuery({
    queryKey: currentUserKey(userId),
    enabled: !!userId,
    queryFn: async ({ signal }) => {
      const response = await getSelf(signal)
      const user: AuthUser & UserWalletData = response.data
      if (!response.success || !user || user.id !== userId)
        throw new Error(response.message || 'Failed to refresh user')
      const { auth } = useAuthStore.getState()
      if (!signal.aborted && userId === auth.user?.id) auth.setUser(user, true)
      return user
    },
    meta: { background: true },
    retry: false,
    refetchInterval: USER_BALANCE_REFRESH_INTERVAL_MS,
    staleTime: USER_BALANCE_REFRESH_INTERVAL_MS,
  })
}
