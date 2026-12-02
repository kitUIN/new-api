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
import { createFileRoute, redirect } from '@tanstack/react-router'
import { useAuthStore } from '@/stores/auth-store'
import { ROLE } from '@/lib/roles'
import { DividendPage } from '@/features/billing-audit/dividend-page'
import {
  billingMonthSearch,
  currentAuditMonth,
} from '@/features/billing-audit/lib'

export const Route = createFileRoute(
  '/_authenticated/billing-audit_/dividends'
)({
  validateSearch: billingMonthSearch,
  beforeLoad: () => {
    const user = useAuthStore.getState().auth.user
    if (!user || user.role < ROLE.ADMIN) throw redirect({ to: '/403' })
  },
  component: DividendRoute,
})

function DividendRoute() {
  const month = Route.useSearch().month ?? currentAuditMonth()
  const navigate = Route.useNavigate()
  return (
    <DividendPage
      key={month}
      month={month}
      onMonthChange={(nextMonth) => {
        void navigate({ search: { month: nextMonth }, replace: true })
      }}
    />
  )
}
