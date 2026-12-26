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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import i18next from 'i18next'
import { toast } from 'sonner'
import { userGroupsKey } from '@/lib/group-queries'
import { updateSystemOption } from '../api'
import type { UpdateOptionRequest } from '../types'

// Configuration keys that require status refresh
const STATUS_RELATED_KEYS = [
  'SystemName',
  'Logo',
  'Footer',
  'ServerAddress',
  'Chats',
  'DemoSiteEnabled',
  'DefaultUseAutoGroup',
  'RequestClientRules',
  'CodexHelper',
  'theme.frontend',
  'HeaderNavModules',
  'SidebarModulesAdmin',
  'Notice',
  'LogConsumeEnabled',
  'USDExchangeRate',
  'DisplayInCurrencyEnabled',
  'DisplayTokenStatEnabled',
  'general_setting.quota_display_type',
  'general_setting.custom_currency_symbol',
  'general_setting.custom_currency_exchange_rate',
  'QQAuthEnabled',
  'QQFriendLink',
  'console_setting.api_info',
  'console_setting.api_info_enabled',
]

export function useUpdateOption({ notify = true } = {}) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (request: UpdateOptionRequest) => updateSystemOption(request),
    onSuccess: (_, variables) => {
      // Always refresh system-options
      queryClient.invalidateQueries({ queryKey: ['system-options'] })

      if (
        variables.key.startsWith('group_ratio_setting.') ||
        [
          'ModelPricing',
          'ModelTokenPrices',
          'ModelPrice',
          'billing_setting.billing_mode',
          'billing_setting.billing_expr',
          'GroupRatio',
          'GroupGroupRatio',
          'GroupTypes',
          'UserUsableGroups',
        ].includes(variables.key)
      ) {
        queryClient.invalidateQueries({ queryKey: ['pricing'] })
      }

      if (
        variables.key.startsWith('group_ratio_setting.') ||
        [
          'GroupRatio',
          'GroupGroupRatio',
          'GroupTypes',
          'UserUsableGroups',
          'AutoGroups',
          'RuleAutoGroupsEnabled',
          'DefaultUseAutoGroup',
          'AutoGroupOrderType',
        ].includes(variables.key)
      ) {
        void queryClient.invalidateQueries({ queryKey: userGroupsKey })
      }

      // If updating frontend-display-related config, also refresh status
      if (
        STATUS_RELATED_KEYS.includes(variables.key) ||
        variables.key.startsWith('console_setting.')
      ) {
        queryClient.invalidateQueries({ queryKey: ['status'] })
        try {
          window.localStorage.removeItem('status')
        } catch {
          /* empty */
        }
      }

      if (notify) toast.success(i18next.t('Setting updated successfully'))
    },
    onError: (error: Error) => {
      if (notify)
        toast.error(error.message || i18next.t('Failed to update setting'))
    },
  })
}
