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

export function isBillingMonth(value: string): boolean {
  return (
    /^(?:20\d{2}|[3-9]\d{3})-(0[1-9]|1[0-2])$/.test(value) && value <= '9998-12'
  )
}

export function shiftBillingMonth(month: string, delta: number): string {
  if (!isBillingMonth(month)) return month
  const [yearStr, monthStr] = month.split('-')
  const totalMonths = Number(yearStr) * 12 + (Number(monthStr) - 1) + delta
  const nextYear = Math.floor(totalMonths / 12)
  const nextMonth = (totalMonths % 12) + 1
  const candidate = `${String(nextYear).padStart(4, '0')}-${String(nextMonth).padStart(2, '0')}`
  return isBillingMonth(candidate) ? candidate : month
}

export const billingMonthSearch = z.object({
  month: z.string().refine(isBillingMonth).optional().catch(undefined),
})

export function currentAuditMonth(): string {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
  }).formatToParts(new Date())
  return `${parts.find((part) => part.type === 'year')?.value}-${parts.find((part) => part.type === 'month')?.value}`
}

export function auditMoney(
  value: string | number,
  minimumFractionDigits = 2,
  maximumFractionDigits = 6
): string {
  return new Intl.NumberFormat(undefined, {
    style: 'currency',
    currency: 'USD',
    currencyDisplay: 'narrowSymbol',
    minimumFractionDigits,
    maximumFractionDigits,
  }).format(Number(value))
}

export function grantMoney(value: number): string {
  return auditMoney(value, 2, 9)
}

// datetime-local drops trailing zero seconds. Always interpret the wall
// clock in Shanghai, independently of the administrator's browser timezone.
export function grantTimestamp(value: string): number {
  if (
    !isBillingDate(value.slice(0, 10)) ||
    !/^T(?:[01]\d|2[0-3]):[0-5]\d(?::[0-5]\d)?$/.test(value.slice(10))
  )
    return NaN
  return Date.parse(`${value}+08:00`) / 1000
}

export function grantDateTime(timestamp: number): string {
  return new Date((timestamp + 8 * 3600) * 1000).toISOString().slice(0, 19)
}

export function grantPeriod(start: string, end: string) {
  // Both seconds are inclusive on screen. The API uses [start, end).
  return {
    start_time: grantTimestamp(start),
    end_time: grantTimestamp(end) + 1,
  }
}

export function monthlyGrantPeriod(month: string) {
  const next = Date.UTC(Number(month.slice(0, 4)), Number(month.slice(5)), 1)
  const lastDate = new Date(next - 1000).toISOString().slice(0, 10)
  return { start: `${month}-01T00:00:00`, end: `${lastDate}T23:59:59` }
}

export function auditTime(timestamp: number): string {
  return new Intl.DateTimeFormat(undefined, {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).format(new Date(timestamp * 1000))
}

export function isBillingDate(value: string): boolean {
  if (
    !/^(?:20\d{2}|[3-9]\d{3})-\d{2}-\d{2}$/.test(value) ||
    value > '9998-12-31'
  )
    return false
  const date = new Date(`${value}T00:00:00Z`)
  return (
    Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value
  )
}

export function nextBillingDate(value: string): string {
  if (!isBillingDate(value)) return ''
  const date = new Date(`${value}T00:00:00Z`)
  const lastDay = new Date(
    Date.UTC(date.getUTCFullYear(), date.getUTCMonth() + 2, 0)
  ).getUTCDate()
  const end = new Date(
    Date.UTC(
      date.getUTCFullYear(),
      date.getUTCMonth() + 1,
      Math.min(date.getUTCDate(), lastDay)
    )
  )
  const result = end.toISOString().slice(0, 10)
  return isBillingDate(result) ? result : ''
}
