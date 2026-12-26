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

export const quotaInput = z
  .object({
    quota_percent: z.number().int().min(1).max(100),
    new_session_percent: z.number().int().min(0).max(99),
  })
  .refine((value) => value.new_session_percent < value.quota_percent, {
    path: ['new_session_percent'],
  })
export type QuotaInput = z.infer<typeof quotaInput>

export function validProxy(value: string): boolean {
  if (!/^(https?|socks5h?):\/\/[^\s/?#]+\/?$/i.test(value)) return false
  try {
    const url = new URL(value)
    return (
      Boolean(url.hostname) &&
      url.port !== '0' &&
      (!url.protocol.startsWith('socks') || Boolean(url.port))
    )
  } catch {
    return false
  }
}

export const proxyChoice = z.object({
  proxy_id: z.number().int().min(-1).optional(),
  proxy: z
    .string()
    .trim()
    .max(4096)
    .refine((v) => !v || validProxy(v)),
})
export type ProxyChoice = z.infer<typeof proxyChoice>

export function proxyLines(text: string, name: string) {
  const lines = [
    ...new Set(
      text
        .split(/\r?\n/)
        .map((line) => line.trim())
        .filter(Boolean)
    ),
  ]
  return lines.map((url, index) => {
    let label = name.trim()
    if (label && lines.length > 1) label += ' #' + (index + 1)
    return { name: label, url }
  })
}

export function proxyFormSchema(editing: boolean) {
  return z
    .object({
      name: z.string().trim().max(128),
      addresses: z.string().trim(),
    })
    .refine((value) => {
      const items = proxyLines(value.addresses, value.name)
      if (!items.length) return editing && Boolean(value.name)
      return (
        items.length <= (editing ? 1 : 200) &&
        items.every((item) => item.name.length <= 128 && validProxy(item.url))
      )
    })
}

export const accountInput = proxyChoice.extend({
  name: z.string().trim().max(128),
  input: z
    .string()
    .trim()
    .max(8192)
    .refine((value) => {
      try {
        const url = new URL(value)
        return Boolean(
          url.searchParams.get('code') && url.searchParams.get('state')
        )
      } catch {
        return false
      }
    }),
})
export type AccountInput = z.infer<typeof accountInput>

export const channelInput = z.object({
  name: z.string().trim().min(1).max(128),
  models: z
    .string()
    .trim()
    .refine((value) => splitModels(value).length > 0),
  concurrency_limit: z.number().int().min(-1).max(100000000),
  supports_responses_websocket: z.boolean().optional(),
  use_responses_websocket: z.boolean().optional(),
  reuse_responses_websocket: z.boolean().optional(),
})
export type AccountChannelInput = z.infer<typeof channelInput>

const threshold = z
  .number()
  .refine((value) => value === 0 || (value >= 0.1 && value <= 100))
export const resetInput = z.object({
  five_hour: threshold,
  seven_day: threshold,
  scheduled: z.string().refine((s) => !s || Date.parse(s) > Date.now()),
})
export type ResetInput = z.infer<typeof resetInput>

export function splitModels(value: string) {
  return [
    ...new Set(
      value
        .split(/[,，\n]/)
        .map((s) => s.trim())
        .filter(Boolean)
    ),
  ]
}
