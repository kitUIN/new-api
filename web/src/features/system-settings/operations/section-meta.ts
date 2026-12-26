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

export const operationsSections = createSectionMeta(
  'operations',
  {
    'request-clients': '客户端识别',
    'codex-helper': 'ChatGPT setup assistant',
    'service-probes': 'serviceProbe.title',
    'relay-assets': 'Temporary URL cache',
    behavior: 'System Behavior',
    monitoring: 'Monitoring & Alerts',
    email: 'SMTP Email',
    worker: 'Worker Proxy',
    logs: 'Log Maintenance',
    performance: 'Performance',
    'update-checker': 'System maintenance',
  },
  'behavior'
)
export const {
  sectionIds: OPERATIONS_SECTION_IDS,
  defaultSection: OPERATIONS_DEFAULT_SECTION,
  getSectionNavItems: getOperationsSectionNavItems,
  getSectionMeta: getOperationsSectionMeta,
} = operationsSections
export type OperationsSectionId = (typeof OPERATIONS_SECTION_IDS)[number]
