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
export function expiryDuration(seconds: number) {
  if (seconds >= 3 * 86400)
    return { key: 'temporary.expiryDays', days: Math.floor(seconds / 86400) }
  if (seconds >= 86400)
    return { key: 'temporary.expiryHours', hours: Math.floor(seconds / 3600) }
  const minutes = Math.max(1, Math.floor(seconds / 60))
  return {
    key: 'temporary.expiryMinutes',
    hours: Math.floor(minutes / 60),
    minutes: minutes % 60,
  }
}

export function groupExpirations(
  lots: { quota: number; expires_at: number }[],
  now: number
) {
  const groups = new Map<number, number>()
  for (const lot of lots) {
    if (lot.expires_at <= now || lot.quota <= 0) continue
    groups.set(lot.expires_at, (groups.get(lot.expires_at) ?? 0) + lot.quota)
  }
  return [...groups].sort(([a], [b]) => a - b)
}
