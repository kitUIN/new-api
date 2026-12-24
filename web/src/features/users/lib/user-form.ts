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
import { quotaUnitsToDollars } from '@/lib/format'
import {
  concurrencyFormValue,
  concurrencyLimitSchema,
} from '@/lib/relay-concurrency'
import { DEFAULT_GROUP } from '../constants'
import { type UserFormData, type User } from '../types'

// ============================================================================
// Form Schema
// ============================================================================

export const userFormSchema = z.object({
  username: z.string().min(1, 'Username is required'),
  display_name: z.string().optional(),
  password: z.string().optional(),
  role: z.number().optional(),
  quota_dollars: z.number().optional(),
  allow_negative_balance: z.boolean(),
  negative_balance_limit_dollars: z.number().min(0),
  concurrency_limit: concurrencyLimitSchema.nullable(),
  group: z.string().optional(),
  remark: z.string().optional(),
  qq_id: z.string().optional(),
})

export type UserFormValues = z.infer<typeof userFormSchema>

// ============================================================================
// Form Defaults
// ============================================================================

export const USER_FORM_DEFAULT_VALUES: UserFormValues = {
  username: '',
  display_name: '',
  password: '',
  role: 1, // Default to common user
  quota_dollars: 0,
  allow_negative_balance: false,
  negative_balance_limit_dollars: 0,
  concurrency_limit: null,
  group: DEFAULT_GROUP,
  remark: '',
  qq_id: '',
}

// ============================================================================
// Form Data Transformation
// ============================================================================

/**
 * Transform form data to API payload
 */
export function transformFormDataToPayload(
  data: UserFormValues,
  userId?: number
): UserFormData & { id?: number } {
  const payload: UserFormData & { id?: number } = {
    username: data.username,
    display_name: data.display_name || data.username,
    password: data.password || undefined,
    concurrency_limit: data.concurrency_limit ?? -1,
  }

  if (userId === undefined) {
    payload.role = data.role || 1 // Default to common user
  } else {
    // For update: quota is adjusted atomically via /api/user/manage, not sent here
    payload.group = data.group
    payload.remark = data.remark || undefined
    payload.qq_id = data.qq_id?.trim() ?? ''
    payload.id = userId
  }

  return payload
}

/**
 * Transform user data to form defaults
 */
export function transformUserToFormDefaults(user: User): UserFormValues {
  return {
    username: user.username,
    display_name: user.display_name,
    password: '',
    role: user.role,
    quota_dollars: quotaUnitsToDollars(user.quota),
    allow_negative_balance: user.allow_negative_balance ?? false,
    negative_balance_limit_dollars: quotaUnitsToDollars(
      user.negative_balance_limit ?? 0
    ),
    concurrency_limit: concurrencyFormValue(user.concurrency_limit),
    group: user.group || DEFAULT_GROUP,
    remark: user.remark || '',
    qq_id: user.qq_id || '',
  }
}
