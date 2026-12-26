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
import { useState } from 'react'

function parseRows<T extends { id: number }>(
  source: string,
  normalize?: (item: T) => T
): T[] {
  try {
    const parsed: unknown = JSON.parse(source || '[]')
    if (!Array.isArray(parsed)) return []
    return parsed.map((item, index) => {
      const row = { ...item, id: item.id || index + 1 } as T
      return normalize ? normalize(row) : row
    })
  } catch {
    return []
  }
}

export function useContentList<T extends { id: number }>(
  source: string,
  enabled: boolean,
  normalize?: (item: T) => T
) {
  const [previousSource, setPreviousSource] = useState(source)
  const [rows, setRows] = useState(() => parseRows(source, normalize))
  const [savedRows, markSaved] = useState(rows)
  const [previousEnabled, setPreviousEnabled] = useState(enabled)
  const [isEnabled, setIsEnabled] = useState(enabled)
  const [selectedIds, setSelectedIds] = useState<number[]>([])
  const hasChanges = rows !== savedRows
  // Pick up fresh options only before editing. A refresh of an unrelated
  // setting must not discard a draft or a change made while saving.
  if (source !== previousSource) {
    setPreviousSource(source)
    if (!hasChanges) {
      const serverRows = parseRows(source, normalize)
      setRows(serverRows)
      markSaved(serverRows)
      setSelectedIds([])
    }
  }
  if (previousEnabled !== enabled) {
    setPreviousEnabled(enabled)
    setIsEnabled(enabled)
  }
  const toggleSelectAll = (checked: boolean) =>
    setSelectedIds(checked ? rows.map((item) => item.id) : [])
  const toggleSelectOne = (id: number, checked: boolean) =>
    setSelectedIds((prev) =>
      checked ? [...prev, id] : prev.filter((item) => item !== id)
    )
  return {
    rows,
    setRows,
    isEnabled,
    setIsEnabled,
    hasChanges,
    markSaved,
    selectedIds,
    setSelectedIds,
    toggleSelectAll,
    toggleSelectOne,
  }
}
