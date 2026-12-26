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
export type KeyValueRow = {
  id: number
  key: string
  value: string
  original?: unknown
}

export function parseRows(text: string): KeyValueRow[] | null {
  if (!text.trim()) return []
  try {
    const parsed: unknown = JSON.parse(text)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed))
      return null
    return Object.entries(parsed).map(([key, original], id) => ({
      id,
      key,
      original,
      value:
        typeof original === 'object'
          ? JSON.stringify(original)
          : String(original),
    }))
  } catch {
    return null
  }
}

function parseValue(
  row: KeyValueRow,
  valueType: 'string' | 'number' | 'any'
): unknown {
  const raw = row.value.trim()
  if (valueType === 'string') return raw
  if (valueType === 'number') return Number(raw) || 0
  // Editing another row should not turn a string such as "0" into a number.
  if (row.original !== undefined) return row.original
  try {
    return JSON.parse(raw)
  } catch {
    return raw
  }
}

export function serializeRows(
  rows: KeyValueRow[],
  valueType: 'string' | 'number' | 'any'
) {
  const values: Record<string, unknown> = Object.create(null)
  const duplicates = new Set<string>()
  for (const row of rows) {
    const key = row.key.trim()
    if (!key) continue
    if (Object.hasOwn(values, key)) duplicates.add(key)
    values[key] = parseValue(row, valueType)
  }
  return {
    text: rows.length ? JSON.stringify(values, null, 2) : '',
    duplicates: Array.from(duplicates),
  }
}
