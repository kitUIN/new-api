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
import { z } from 'zod'
import { concurrencyLimitSchema } from '@/lib/relay-concurrency'

export const concurrencyFieldsSchema = z.object({
  group_default: concurrencyLimitSchema,
  user_default: concurrencyLimitSchema,
  channel_default: concurrencyLimitSchema,
  queue_limit: concurrencyLimitSchema,
})

type ConcurrencyFields = z.infer<typeof concurrencyFieldsSchema>

function parsePolicy(value: string): Partial<ConcurrencyFields> {
  return JSON.parse(value || '{}')
}

export function concurrencyFields(value: string): ConcurrencyFields {
  const policy = parsePolicy(value)
  return {
    group_default: policy.group_default ?? 0,
    user_default: policy.user_default ?? 4,
    channel_default: policy.channel_default ?? 8,
    queue_limit: policy.queue_limit ?? 4,
  }
}

export function mergeConcurrencyPolicy(
  value: string,
  fields: ConcurrencyFields
): string {
  // Keep existing group, user and channel overrides outside the editable form.
  return JSON.stringify({ ...parsePolicy(value), ...fields })
}
