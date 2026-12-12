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

// Key by the editor row, not the mutable group name.
export type GroupChannelEdits = Map<
  string,
  { group: string; rows: GroupChannelDraft[]; duplicate?: boolean }
>

type GroupRow = {
  _id: string
  name: string
  type: 'billing' | 'user'
  mode: 'standard' | 'combination'
}

export function syncChannelEdits(
  edits: GroupChannelEdits,
  groups: GroupRow[]
): GroupChannelEdits {
  if (!edits.size) return edits
  const next: GroupChannelEdits = new Map()
  for (const row of groups) {
    const draft = edits.get(row._id)
    if (!draft || row.type !== 'billing' || row.mode !== 'standard') continue
    const group = row.name.trim()
    const duplicate = groups.some(
      (other) => other._id !== row._id && other.name.trim() === group
    )
    next.set(row._id, { group, rows: draft.rows, duplicate })
  }
  return next
}

export type GroupChannelSettings = {
  GroupRatio: string
  GroupTypes: string
  GroupCombinations: string
}

// Validate every edited row before the first settings request. The JSON editor
// can also remove a group or turn it into a combination while drafts exist.
export function prepareChannelEdits(
  edits: GroupChannelEdits,
  values: GroupChannelSettings
) {
  const bindings = []
  if (edits.size) {
    const ratios = JSON.parse(values.GroupRatio || '{}')
    const types = JSON.parse(values.GroupTypes || '{}')
    const combinations = JSON.parse(values.GroupCombinations || '{}')
    for (const [id, { group, rows, duplicate }] of edits) {
      const parsed = groupChannelRows.safeParse(rows)
      if (
        !group ||
        group.includes(',') ||
        duplicate ||
        !parsed.success ||
        !Object.hasOwn(ratios, group) ||
        types[group] === 'user' ||
        Object.hasOwn(combinations, group)
      )
        return { success: false as const, group }
      bindings.push({ id, group, channels: parsed.data })
    }
  }
  return { success: true as const, bindings }
}
