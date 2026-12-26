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
import { isAxiosError } from 'axios'
import { createFileRoute, redirect } from '@tanstack/react-router'
import { useAuthStore } from '@/stores/auth-store'
import { getSelf } from '@/lib/api'
import { currentUserKey } from '@/lib/session'
import { AuthenticatedLayout } from '@/components/layout'

export const Route = createFileRoute('/_authenticated')({
  beforeLoad: async ({ location, context }) => {
    const { auth } = useAuthStore.getState()
    const signIn = () =>
      redirect({ to: '/sign-in', search: { redirect: location.href } })
    if (!auth.user) throw signIn()
    if (auth.verified) return

    // A network interruption or server error does not invalidate a session.
    const result = await getSelf().catch((error: unknown) => {
      if (isAxiosError(error) && error.response?.status === 401) return null
      throw error
    })
    if (auth.epoch !== useAuthStore.getState().auth.epoch) throw signIn()
    if (!result?.success || !result.data || result.data.id !== auth.user.id) {
      auth.reset()
      throw signIn()
    }
    auth.setUser(result.data, true)
    context.queryClient.setQueryData(currentUserKey(auth.user.id), result.data)
  },
  component: SessionLayout,
})

function SessionLayout() {
  const { user, epoch } = useAuthStore((state) => state.auth)
  return user ? <AuthenticatedLayout key={epoch} /> : null
}
