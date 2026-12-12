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
import { useMemo } from 'react'
import { Tag as TagIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useSystemConfigStore } from '@/stores/system-config-store'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { RatioBadge } from '@/components/ratio-badge'
import {
  BILLING_PRICING_VARS,
  MATCH_CONTAINS,
  MATCH_EQ,
  MATCH_EXISTS,
  MATCH_GTE,
  MATCH_LT,
  MATCH_RANGE,
  SOURCE_TIME,
  normalizeTierLabel,
  parseTiersFromExpr,
  splitBillingExprAndRequestRules,
  tryParseRequestRuleExpr,
  type ParsedTier,
  type RequestCondition,
  type RequestRuleGroup,
  type TierCondition,
} from '../lib/billing-expr'

type DynamicPricingBreakdownProps = {
  billingExpr: string | null | undefined
  /**
   * Label of the tier that fired for the current request. When provided,
   * the corresponding row is highlighted and tagged as "Matched". Used by
   * the usage-log details dialog to show which tier the engine selected.
   */
  matchedTierLabel?: string | null
  /**
   * Hide cache-pricing columns regardless of the per-tier values. The log
   * details dialog passes this when the actual request did not consume any
   * cache tokens, so users only see pricing rows that were relevant to the
   * call they are inspecting. Defaults to false (show all configured prices).
   */
  hideCacheColumns?: boolean
  priceMultiplier?: number
  formatUnitPrice?: (value: number) => string
  applicableTiers?: ParsedTier[]
  tokenUnitLabel?: string
  variant?: 'default' | 'compact'
}

const VAR_LABELS: Record<string, string> = {
  p: 'Input',
  c: 'Output',
  len: 'Length',
  group: 'Group',
}
const OP_LABELS: Record<string, string> = {
  '<': '<',
  '<=': '≤',
  '>': '>',
  '>=': '≥',
  '==': '=',
}
const TIME_FUNC_LABELS: Record<string, string> = {
  hour: 'Hour',
  minute: 'Minute',
  weekday: 'Weekday',
  month: 'Month',
  day: 'Day',
}

function formatTokenHint(value: string | number): string {
  const n = Number(value)
  if (!Number.isFinite(n) || n === 0) return ''
  if (n >= 1_000_000) {
    return `${(n / 1_000_000).toFixed(n % 1_000_000 === 0 ? 0 : 1)}M`
  }
  if (n >= 1000) {
    return `${(n / 1000).toFixed(n % 1000 === 0 ? 0 : 1)}K`
  }
  return String(n)
}

function formatConditionSummary(
  conditions: TierCondition[],
  t: (key: string) => string
): string {
  return conditions
    .map((c) => {
      const varLabel = t(VAR_LABELS[c.var] || c.var)
      if (c.var === 'group') {
        return `${varLabel} = ${c.value}`
      }
      const hint = formatTokenHint(c.value)
      return `${varLabel} ${OP_LABELS[c.op] || c.op} ${hint || c.value}`
    })
    .filter(Boolean)
    .join(' && ')
}

function describeCondition(
  cond: RequestCondition,
  t: (key: string) => string
): string {
  if (cond.source === SOURCE_TIME) {
    const fn = t(TIME_FUNC_LABELS[cond.timeFunc] || cond.timeFunc)
    const tz = cond.timezone || 'UTC'
    if (cond.mode === MATCH_RANGE) {
      return `${fn} ${cond.rangeStart}:00~${cond.rangeEnd}:00 (${tz})`
    }
    const opMap: Record<string, string> = {
      [MATCH_EQ]: '=',
      [MATCH_GTE]: '≥',
      [MATCH_LT]: '<',
    }
    return `${fn} ${opMap[cond.mode] || '='} ${cond.value} (${tz})`
  }
  const src = cond.source === 'header' ? t('Header') : t('Body param')
  const path = cond.path || ''
  if (cond.mode === MATCH_EXISTS) return `${src} ${path} ${t('Exists')}`
  if (cond.mode === MATCH_CONTAINS) {
    return `${src} ${path} ${t('Contains')} "${cond.value}"`
  }
  const opMap: Record<string, string> = {
    eq: '=',
    gt: '>',
    gte: '≥',
    lt: '<',
    lte: '≤',
  }
  return `${src} ${path} ${opMap[cond.mode] || '='} ${cond.value}`
}

function describeGroup(
  group: RequestRuleGroup,
  t: (key: string) => string
): string {
  return (group.conditions || [])
    .map((c) => describeCondition(c, t))
    .join(' && ')
}

export function DynamicPricingBreakdown({
  billingExpr,
  matchedTierLabel,
  hideCacheColumns = false,
  priceMultiplier = 1,
  formatUnitPrice,
  applicableTiers,
  tokenUnitLabel,
  variant = 'default',
}: DynamicPricingBreakdownProps) {
  const { t } = useTranslation()
  const isCompact = variant === 'compact'
  const expr = billingExpr || ''
  const currency = useSystemConfigStore((s) => s.config.currency)

  const { symbol, rate } = useMemo(() => {
    if (currency.quotaDisplayType === 'CNY') {
      return { symbol: '¥', rate: currency.usdExchangeRate || 7 }
    }
    if (currency.quotaDisplayType === 'CUSTOM') {
      return {
        symbol: currency.customCurrencySymbol || '¤',
        rate: currency.customCurrencyExchangeRate || 1,
      }
    }
    return { symbol: '$', rate: 1 }
  }, [currency])

  const { tiers, ruleGroups } = useMemo(() => {
    const split = splitBillingExprAndRequestRules(expr)
    const parsedTiers = applicableTiers ?? parseTiersFromExpr(split.billingExpr)
    const parsedRules = tryParseRequestRuleExpr(split.requestRuleExpr || '')
    return {
      tiers: parsedTiers,
      ruleGroups: parsedRules || [],
    }
  }, [expr, applicableTiers])

  const hasTiers = tiers.length > 0
  const hasRules = ruleGroups.length > 0
  const normalizedMatchedTierLabel = normalizeTierLabel(
    matchedTierLabel ?? undefined
  )
  const effectivePriceMultiplier =
    Number.isFinite(priceMultiplier) && priceMultiplier >= 0
      ? priceMultiplier
      : 1
  const renderPrice =
    formatUnitPrice ??
    ((value: number) =>
      `${symbol}${(value * effectivePriceMultiplier * rate).toFixed(4)}`)

  if (!expr) return null

  if (!hasTiers) {
    if (isCompact) {
      return (
        <div className='min-w-0 space-y-2'>
          <div className='text-muted-foreground text-[11px]'>
            {t('Special billing expression')} ·{' '}
            {t('Unable to parse structured pricing')}
          </div>
          <code className='border-border/60 bg-muted/35 text-foreground dark:bg-muted/20 block rounded-lg border p-2.5 font-mono text-xs leading-relaxed break-all'>
            {expr}
          </code>
        </div>
      )
    }
    return (
      <section className='min-w-0 py-4'>
        <div className='mb-3 flex items-center gap-2'>
          <span className='inline-flex size-6 items-center justify-center rounded-lg bg-amber-100 text-amber-700 shadow-sm dark:bg-amber-500/20 dark:text-amber-300'>
            <TagIcon className='size-3.5' />
          </span>
          <div>
            <div className='text-foreground text-base font-medium'>
              {t('Special billing expression')}
            </div>
            <div className='text-muted-foreground text-xs'>
              {t('Unable to parse structured pricing')}
            </div>
          </div>
        </div>
        <div className='text-muted-foreground mb-1 text-[10px] font-medium tracking-wider uppercase'>
          {t('Raw expression')}
        </div>
        <code className='text-muted-foreground block text-xs break-all'>
          {expr}
        </code>
      </section>
    )
  }

  const visiblePriceFields = BILLING_PRICING_VARS.filter((v) => {
    if (!hasTiers) return false
    if (hideCacheColumns && v.group === 'cache') return false
    return tiers.some(
      (tier) => Number(tier[v.field as string as keyof ParsedTier] || 0) > 0
    )
  })

  return (
    <section
      className={cn('min-w-0', isCompact ? 'space-y-3' : 'py-3 sm:py-4')}
    >
      {isCompact ? (
        <p className='text-muted-foreground text-[11px] leading-relaxed'>
          {t('Prices vary by usage tier and request conditions')}
        </p>
      ) : (
        <div className='mb-3 flex items-start gap-2 sm:mb-4'>
          <span className='mt-0.5 inline-flex size-6 items-center justify-center rounded-lg bg-amber-100 text-amber-700 shadow-sm dark:bg-amber-500/20 dark:text-amber-300'>
            <TagIcon className='size-3.5' />
          </span>
          <div>
            <div className='text-foreground text-base font-medium'>
              {t('Dynamic Pricing')}
            </div>
            <div className='text-muted-foreground text-xs'>
              {t('Prices vary by usage tier and request conditions')}
            </div>
          </div>
        </div>
      )}

      {hasTiers && (
        <div
          className={cn(!isCompact && 'mb-3 sm:mb-4', isCompact && 'space-y-2')}
        >
          <div
            className={cn(
              isCompact
                ? 'text-muted-foreground text-[11px] font-medium'
                : 'text-foreground mb-2 text-sm font-semibold'
            )}
          >
            {t('Tiered price table')}
            {tokenUnitLabel && ` / ${tokenUnitLabel} tokens`}
          </div>
          <div className='space-y-1.5 sm:hidden'>
            {tiers.map((tier, i) => {
              const condSummary = formatConditionSummary(tier.conditions, t)
              const isMatched =
                normalizedMatchedTierLabel !== '' &&
                normalizeTierLabel(tier.label) === normalizedMatchedTierLabel
              return (
                <div
                  key={`tier-mobile-${i}`}
                  className={cn(
                    'rounded-lg border p-2.5',
                    isMatched
                      ? 'border-emerald-500/35 bg-emerald-500/[0.06] dark:bg-emerald-500/12'
                      : 'border-border/70 bg-muted/25 dark:bg-muted/15'
                  )}
                >
                  <div className='mb-1.5 flex flex-wrap items-center gap-1.5'>
                    <Badge
                      variant='secondary'
                      className='rounded-md bg-blue-100 text-blue-700 dark:bg-blue-500/20 dark:text-blue-300'
                    >
                      {tier.label || t('Default')}
                    </Badge>
                    {isMatched && (
                      <Badge
                        variant='secondary'
                        className='rounded-md bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300'
                      >
                        {t('Matched')}
                      </Badge>
                    )}
                  </div>
                  {condSummary && (
                    <div className='text-muted-foreground mb-1.5 font-mono text-[11px]'>
                      {condSummary}
                    </div>
                  )}
                  <div className='grid grid-cols-2 gap-x-3 gap-y-1.5'>
                    {visiblePriceFields.map((v) => {
                      const value = Number(
                        tier[v.field as string as keyof ParsedTier] || 0
                      )
                      return (
                        <div key={v.field} className='min-w-0'>
                          <div className='text-muted-foreground truncate text-[10px] font-medium tracking-wider uppercase'>
                            {t(v.shortLabel)}
                          </div>
                          <div
                            className={cn(
                              'font-mono font-semibold break-words tabular-nums',
                              isCompact ? 'text-xs' : 'text-sm'
                            )}
                          >
                            {value > 0 ? renderPrice(value) : '-'}
                          </div>
                        </div>
                      )
                    })}
                  </div>
                </div>
              )
            })}
          </div>
          <div
            className={cn(
              'hidden overflow-x-auto sm:block',
              isCompact && 'border-border/70 overflow-hidden rounded-lg border'
            )}
          >
            <Table
              className={cn(
                isCompact
                  ? 'text-xs [&_td]:py-2 [&_td]:text-xs [&_td_*]:text-xs [&_th]:h-8 [&_th]:text-[11px] [&_th_*]:text-[11px]'
                  : 'text-sm'
              )}
            >
              <TableHeader>
                <TableRow
                  className={cn(
                    isCompact
                      ? 'bg-muted/40 hover:bg-muted/40 dark:bg-muted/25 dark:hover:bg-muted/25'
                      : 'hover:bg-transparent'
                  )}
                >
                  <TableHead className='text-muted-foreground py-2 font-medium'>
                    {t('Tier')}
                  </TableHead>
                  {visiblePriceFields.map((v) => (
                    <TableHead
                      key={v.field}
                      className='text-muted-foreground py-2 text-right font-medium'
                    >
                      {t(v.shortLabel)}
                    </TableHead>
                  ))}
                </TableRow>
              </TableHeader>
              <TableBody>
                {tiers.map((tier, i) => {
                  const condSummary = formatConditionSummary(tier.conditions, t)
                  const isMatched =
                    normalizedMatchedTierLabel !== '' &&
                    normalizeTierLabel(tier.label) ===
                      normalizedMatchedTierLabel
                  return (
                    <TableRow
                      key={`tier-${i}`}
                      className={cn(
                        isMatched &&
                          'bg-emerald-500/[0.07] hover:bg-emerald-500/[0.1] dark:bg-emerald-500/12 dark:hover:bg-emerald-500/16'
                      )}
                    >
                      <TableCell className='py-2.5 align-top'>
                        <div className='flex flex-wrap items-center gap-1.5'>
                          <Badge
                            variant='secondary'
                            className='rounded-md bg-blue-100 text-blue-700 dark:bg-blue-500/20 dark:text-blue-300'
                          >
                            {tier.label || t('Default')}
                          </Badge>
                          {isMatched && (
                            <Badge
                              variant='secondary'
                              className='rounded-md bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300'
                            >
                              {t('Matched')}
                            </Badge>
                          )}
                        </div>
                        {condSummary && (
                          <div className='text-muted-foreground mt-1 font-mono text-[11px]'>
                            {condSummary}
                          </div>
                        )}
                      </TableCell>
                      {visiblePriceFields.map((v) => {
                        const value = Number(
                          tier[v.field as string as keyof ParsedTier] || 0
                        )
                        return (
                          <TableCell
                            key={v.field}
                            className='py-2.5 text-right align-top font-mono tabular-nums'
                          >
                            {value > 0 ? (
                              <span
                                className={cn(
                                  'font-semibold',
                                  isMatched &&
                                    'text-emerald-700 dark:text-emerald-300'
                                )}
                              >
                                {renderPrice(value)}
                              </span>
                            ) : (
                              <span className='text-muted-foreground'>-</span>
                            )}
                          </TableCell>
                        )
                      })}
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          </div>
        </div>
      )}

      {hasRules && (
        <div className={cn(isCompact && 'space-y-1.5')}>
          <div
            className={cn(
              isCompact
                ? 'text-muted-foreground text-[11px] font-medium'
                : 'text-foreground mb-2 text-sm font-semibold'
            )}
          >
            {t('Conditional multipliers')}
          </div>
          <ul className='space-y-1.5'>
            {ruleGroups.map((group, gi) => (
              <li
                key={`group-${gi}`}
                className={cn(
                  'flex items-center justify-between gap-3 rounded-lg px-3 py-2',
                  isCompact
                    ? 'border-border/70 bg-muted/35 dark:bg-muted/20 border'
                    : 'bg-muted/50'
                )}
              >
                <span
                  className={cn(
                    'text-foreground break-all',
                    isCompact ? 'font-mono text-xs' : 'text-sm'
                  )}
                >
                  {describeGroup(group, t)}
                </span>
                <RatioBadge ratio={group.multiplier} />
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}
