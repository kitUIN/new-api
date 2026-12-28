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

export const reasoningEfforts = [
  'none',
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
  'ultra',
] as const

const text = z
  .string()
  .trim()
  .min(1)
  .regex(/^[^\p{Cc}]+$/u)
const tokens = z.number().int().positive().optional()
const preferences = z.object({
  model: text,
  reasoning_effort: z.enum(reasoningEfforts),
  context_window: tokens,
  auto_compact_token_limit: tokens,
  websocket: z.boolean(),
})

export const ccSwitchPreferences = preferences.refine(
  ({ context_window, auto_compact_token_limit }) =>
    context_window === undefined ||
    auto_compact_token_limit === undefined ||
    auto_compact_token_limit <= Math.floor(context_window * 0.9),
  { path: ['auto_compact_token_limit'], message: 'threshold' }
)

export type CCSwitchPreferences = z.infer<typeof ccSwitchPreferences>
export type CCSwitchProfile = CCSwitchPreferences & { id: string; name: string }
export type CCSwitchProfiles = {
  profiles: CCSwitchProfile[]
  default_id: string
}

export const emptyCCSwitchProfiles = '{"profiles":[],"default_id":""}'

export function readCCSwitchProfiles(value: string): CCSwitchProfiles {
  return JSON.parse(value) as CCSwitchProfiles
}
