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

export function refundAmountToCents(value: string): number {
  if (!/^\d+(\.\d{1,2})?$/.test(value)) return 0
  const [whole, fraction = ''] = value.split('.')
  const cents = Number(whole) * 100 + Number(fraction.padEnd(2, '0'))
  return Number.isSafeInteger(cents) ? cents : 0
}

export function refundAmountSchema(maximum: number, message: string) {
  return z.object({
    amount: z.string().refine((value) => {
      const cents = refundAmountToCents(value)
      return cents > 0 && cents <= maximum
    }, message),
  })
}

export function refundMoney(cents: number): string {
  return `$${(cents / 100).toFixed(2)}`
}

export function isWeChatPayment(...values: (string | undefined)[]): boolean {
  return values.some((value) => /wxpay|wechat|weixin|微信/i.test(value ?? ''))
}
