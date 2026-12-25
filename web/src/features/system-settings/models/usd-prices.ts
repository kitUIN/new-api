export const priceFields = {
  InputPrice: 'input',
  OutputPrice: 'output',
  CacheReadPrice: 'cache_read',
  CacheWritePrice: 'cache_write',
  CacheWrite1hPrice: 'cache_write_1h',
  ImagePrice: 'image',
  AudioInputPrice: 'audio_input',
  AudioOutputPrice: 'audio_output',
} as const

export type PriceField = keyof typeof priceFields
export type TokenPrices = { input: number; output: number } & Partial<
  Record<(typeof priceFields)[PriceField], number>
>
export type PriceCatalog = Record<string, TokenPrices>
const keys = Object.keys(priceFields) as PriceField[]

// The editor presents one column per price. Persist all columns together.
export function splitPrices(source: string): Record<PriceField, string> {
  const catalog: PriceCatalog = JSON.parse(source || '{}')
  return Object.fromEntries(
    keys.map((key) => [
      key,
      JSON.stringify(
        Object.fromEntries(
          Object.entries(catalog).flatMap(([name, row]) => {
            const value = row[priceFields[key]]
            return value == null ? [] : [[name, value]]
          })
        )
      ),
    ])
  ) as Record<PriceField, string>
}

export function joinPrices(fields: Record<PriceField, string>): string {
  const catalog: Record<string, Partial<TokenPrices>> = Object.create(null)
  for (const key of keys) {
    const column: Record<string, number> = JSON.parse(fields[key] || '{}')
    if (!column || typeof column !== 'object' || Array.isArray(column))
      throw new Error('Invalid USD price')
    for (const [name, value] of Object.entries(column)) {
      if (!name.trim() || !Number.isFinite(value) || value < 0)
        throw new Error('Invalid USD price')
      const row = (catalog[name] ??= {})
      row[priceFields[key]] = value
    }
  }
  for (const row of Object.values(catalog)) {
    if (row.input == null || row.output == null)
      throw new Error(
        'Input and output prices are required. Enter 0 for free usage.'
      )
  }
  return JSON.stringify(catalog)
}

export function parsePriceRow(
  fields: Record<string, string>
): TokenPrices | undefined {
  const entries = Object.entries(fields).filter(([, value]) => value?.trim())
  if (!entries.length) return undefined
  const row = Object.fromEntries(entries.map(([k, v]) => [k, Number(v)]))
  if (Object.values(row).some((v) => !Number.isFinite(v) || v < 0))
    throw new Error('Invalid USD price')
  if (row.input == null || row.output == null)
    throw new Error(
      'Input and output prices are required. Enter 0 for free usage.'
    )
  return { ...row, input: row.input, output: row.output }
}

export function combinedPriceUpdate(tokenPrices: string, fixedPrices: string) {
  return {
    key: 'ModelPricing',
    value: JSON.stringify({
      ModelTokenPrices: tokenPrices,
      ModelPrice: fixedPrices,
    }),
  }
}

export function pricingUpdates(fields: Record<string, string>) {
  const tokenPrices = joinPrices(fields as Record<PriceField, string>)
  return [
    combinedPriceUpdate(tokenPrices, fields.ModelPrice),
    ...Object.entries(fields)
      .filter(
        ([key]) => key !== 'ModelPrice' && !Object.hasOwn(priceFields, key)
      )
      .map(([key, value]) => ({ key, value })),
  ]
}
