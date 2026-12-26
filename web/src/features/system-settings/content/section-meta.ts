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

export const contentSections = createSectionMeta(
  'content',
  {
    dashboard: 'Data Dashboard',
    announcements: 'Announcements',
    'api-info': 'API Addresses',
    faq: 'FAQ',
    'uptime-kuma': 'Uptime Kuma',
    chat: 'Chat Presets',
    drawing: 'Drawing',
  },
  'dashboard'
)
export const {
  sectionIds: CONTENT_SECTION_IDS,
  defaultSection: CONTENT_DEFAULT_SECTION,
  getSectionNavItems: getContentSectionNavItems,
  getSectionMeta: getContentSectionMeta,
} = contentSections
export type ContentSectionId = (typeof CONTENT_SECTION_IDS)[number]
