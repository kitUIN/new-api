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
import { createSectionMeta } from '../utils/section-meta'

export const authSections = createSectionMeta(
  'auth',
  {
    'basic-auth': 'Basic Authentication',
    oauth: 'OAuth Integrations',
    passkey: 'Passkey Authentication',
    'bot-protection': 'Bot Protection',
    'custom-oauth': 'Custom OAuth',
  },
  'basic-auth'
)
export const {
  sectionIds: AUTH_SECTION_IDS,
  defaultSection: AUTH_DEFAULT_SECTION,
  getSectionNavItems: getAuthSectionNavItems,
  getSectionMeta: getAuthSectionMeta,
} = authSections
export type AuthSectionId = (typeof AUTH_SECTION_IDS)[number]
