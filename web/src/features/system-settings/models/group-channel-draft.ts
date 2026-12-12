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
import type { GroupBoundChannel } from '../types'

// Keep the input text while editing. In particular, an empty field is not zero.
function optionalInteger(min: number, max: number) {
  return z
    .string()
    .trim()
    .regex(/^-?\d+$|^$/)
    .transform((value) => (value === '' ? undefined : Number(value)))
    .pipe(z.number().int().min(min).max(max).optional())
}

export const groupChannelRows = z.array(
  z.object({
    id: z.number().int().positive(),
    overrides: z.object({
      priority: optionalInteger(-2147483648, 2147483647),
      weight: optionalInteger(0, 100000000),
      concurrency_limit: optionalInteger(0, 100000000),
    }),
  })
)

export type GroupChannelDraft = z.input<typeof groupChannelRows>[number]

export function groupChannelDraft(
  channel: GroupBoundChannel
): GroupChannelDraft {
  return {
    id: channel.id,
    overrides: {
      priority: String(channel.overrides?.priority ?? ''),
      weight: String(channel.overrides?.weight ?? ''),
      concurrency_limit: String(channel.overrides?.concurrency_limit ?? ''),
    },
  }
}
