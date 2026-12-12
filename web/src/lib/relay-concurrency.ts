import { z } from 'zod'

export const maxConcurrency = 100000000
export const concurrencyLimitSchema = z
  .number()
  .int()
  .min(0)
  .max(maxConcurrency)

// Form fields use null for a blank input. The update API uses -1 to reset
// to the inherited setting, since omitting a field must preserve its value.
export function concurrencyFormValue(limit?: number | null) {
  return limit != null && limit >= 0 ? limit : null
}
