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
import { t } from 'i18next'

export function getUserDisplayName(
  displayName?: string,
  username?: string,
  userId?: number
) {
  const nickname = displayName?.trim()
  const trimmed = username?.trim()
  return nickname || trimmed || (userId ? `#${userId}` : t('Unknown') || '—')
}

export function formatUserSecondary(
  displayName?: string,
  username?: string,
  userId?: number
) {
  const nickname = displayName?.trim()
  const trimmed = username?.trim()
  const usernameLabel = nickname && trimmed !== nickname ? trimmed : ''
  const idLabel = userId && (nickname || trimmed) ? `#${userId}` : ''
  return [usernameLabel, idLabel].filter(Boolean).join(' / ')
}

export function formatUserLabel(
  displayName?: string,
  username?: string,
  userId?: number
) {
  const primary = getUserDisplayName(displayName, username, userId)
  const secondary = formatUserSecondary(displayName, username, userId)
  return secondary ? `${primary} (${secondary})` : primary
}
