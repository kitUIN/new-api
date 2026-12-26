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

const quickSetup = z.object({
  enabled: z.boolean(),
  name: z
    .string()
    .trim()
    .min(1)
    .refine((name) => new TextEncoder().encode(name).length <= 50),
  group: z.string().trim().max(255),
  lifetime_days: z.number().int().min(0).max(36500),
  quota_usd: z.number().min(0.000000001).max(1_000_000_000).nullable(),
})

export const helperSchema = z.object({
  config_revision: z.number().int().nonnegative(),
  enabled: z.boolean(),
  grant_ttl_seconds: z.number().int().positive().max(9223372036),
  url: z.string().trim(),
  provider_id: z.string().regex(/^[A-Za-z][A-Za-z0-9_-]{0,63}$/),
  provider_name: z.string().trim().min(1),
  remote_compaction: z.boolean(),
  model: z
    .string()
    .trim()
    .regex(/^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$/),
  reasoning_effort: z.enum([
    'none',
    'minimal',
    'low',
    'medium',
    'high',
    'xhigh',
  ]),
  full_access: z.boolean(),
  wire_api: z.literal('responses'),
  quick_setup: quickSetup,
})

export type HelperSettings = z.infer<typeof helperSchema>

export const savedHelperSchema = helperSchema.extend({
  quick_setup: quickSetup.default({
    enabled: true,
    name: 'Codex Helper',
    group: '',
    lifetime_days: 0,
    quota_usd: null,
  }),
})
