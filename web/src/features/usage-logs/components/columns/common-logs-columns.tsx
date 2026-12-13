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
import { type ReactNode, useMemo, useState } from 'react'
import { type ColumnDef } from '@tanstack/react-table'
import { Layers01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import {
  ArrowUpDown,
  CircleAlert,
  Coins,
  Sparkles,
  KeyRound,
  Upload,
  Download,
  Package,
  SquarePen,
  FileText,
  Zap,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import {
  getQQAvatarUrl,
  getUserAvatarFallback,
  getUserAvatarStyle,
} from '@/lib/avatar'
import {
  formatBillingCurrencyFromUSD,
  getCurrencyDisplay,
} from '@/lib/currency'
import {
  formatUseTime,
  formatLogQuota,
  formatTimestampToDate,
} from '@/lib/format'
import { cn } from '@/lib/utils'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { DataTableColumnHeader } from '@/components/data-table'
import { formatRatioLabel, RatioBadge } from '@/components/ratio-badge'
import { StatusBadge, type StatusBadgeProps } from '@/components/status-badge'
import { LOG_TYPE_ALL_VALUE, LOG_TYPE_ENUM } from '../../constants'
import {
  formatModelName,
  getFirstResponseTimeColor,
  getResponseTimeColor,
  getTieredBillingSummary,
  getFastModeLabel,
  getGroupRatioValue,
  getLogGroupPricing,
  getServiceTierLabel,
  hasAnyCacheTokens,
  parseLogOther,
  isViolationFeeLog,
} from '../../lib/format'
import {
  formatChannelAffinitySessionKey,
  getChannelAffinitySessionKey,
  getLogCompactionLabel,
  getUsageLogSessionKeyInfo,
  isDisplayableLogType,
  isTimingLogType,
  getLogTypeConfig,
  getLogRequestModeLabel,
  getLogUpstreamAccountLabel,
  getLogUserName,
  isPerCallBilling,
} from '../../lib/utils'
import type { LogOtherData, UsageLog } from '../../types'
import { DetailsDialog } from '../dialogs/details-dialog'
import { GroupRoutePopover } from '../dialogs/route-section'
import { ModelBadge } from '../model-badge'
import { PendingLogTiming } from '../pending-log-timing'
import { ReasoningEffortAutoIcon } from '../reasoning-effort-auto-icon'
import { ReasoningEffortBadge } from '../reasoning-effort-badge'
import { RequestBodyCell } from '../request-body-cell'
import { useUsageLogsContext } from '../usage-logs-provider'

export interface DetailSegment {
  text: string
  muted?: boolean
  danger?: boolean
}

function renderFastModeIcon(
  other: LogOtherData | null,
  t: (key: string) => string
) {
  const label = getFastModeLabel(other, t)
  if (!label) return null

  const isUltrafast = getServiceTierLabel(other) === 'ultrafast'
  return (
    <span
      className={cn(
        'inline-flex shrink-0 items-center',
        isUltrafast ? 'text-purple-400 dark:text-purple-300' : 'text-amber-500'
      )}
      role='img'
      aria-label={label}
      title={label}
    >
      <Zap className='size-3 fill-current' aria-hidden='true' />
      {isUltrafast && (
        <Zap className='size-3 fill-current' aria-hidden='true' />
      )}
    </span>
  )
}

const DETAIL_TOOLTIP_CONTENT_CLASS = 'w-fit max-w-[calc(100vw-2rem)]'
const DETAIL_TOOLTIP_ROW_CLASS =
  'grid min-w-48 grid-cols-[1fr_max-content] items-center gap-x-4'
const DETAIL_TOOLTIP_BORDER_ROW_CLASS = cn(
  DETAIL_TOOLTIP_ROW_CLASS,
  'border-border/60 border-t pt-1'
)
const DETAIL_TOOLTIP_VALUE_CLASS = 'text-right font-mono tabular-nums'

function UnitPriceValue(props: { value: string; tierIcon: ReactNode }) {
  return (
    <span
      className={cn(
        DETAIL_TOOLTIP_VALUE_CLASS,
        'inline-flex items-center gap-1'
      )}
    >
      {props.value}
      {props.tierIcon}
    </span>
  )
}

function formatRatioCompact(ratio: number | undefined): string {
  if (ratio == null || !Number.isFinite(ratio)) return '-'
  return ratio % 1 === 0
    ? String(ratio)
    : ratio.toFixed(4).replace(/\.?0+$/, '')
}

function formatCompactId(value: string): string {
  if (value.length <= 14) return value
  return `${value.slice(0, 6)}...${value.slice(-6)}`
}

export function getGroupRatioText(other: LogOtherData | null): string | null {
  const ratio = getGroupRatioValue(other)
  return ratio == null ? null : `${formatRatioCompact(ratio)}x`
}

function toPositiveNumber(value: unknown): number {
  const parsed = Number(value)
  if (!Number.isFinite(parsed) || parsed <= 0) return 0
  return parsed
}

function formatTokenCount(value: number): string {
  return toPositiveNumber(value).toLocaleString()
}

export function getCacheReadTokens(
  log: UsageLog,
  other: LogOtherData | null
): number {
  return toPositiveNumber(log.cache_read_tokens || other?.cache_tokens)
}

export function getCacheWriteTokens(
  log: UsageLog,
  other: LogOtherData | null
): number {
  const cacheWriteTokens = toPositiveNumber(log.cache_write_tokens)
  if (cacheWriteTokens > 0) return cacheWriteTokens

  const cacheWrite5m = toPositiveNumber(other?.cache_creation_tokens_5m)
  const cacheWrite1h = toPositiveNumber(other?.cache_creation_tokens_1h)
  const splitCacheWriteTokens = cacheWrite5m + cacheWrite1h
  if (splitCacheWriteTokens > 0) return splitCacheWriteTokens

  return toPositiveNumber(other?.cache_creation_tokens)
}

export function getPrimaryInputTokens(
  log: UsageLog,
  other: LogOtherData | null
): number {
  const explicitTotalInputTokens = toPositiveNumber(other?.input_tokens_total)
  return explicitTotalInputTokens > 0
    ? explicitTotalInputTokens
    : toPositiveNumber(log.prompt_tokens)
}

export function getCacheHitRate(
  log: UsageLog,
  other: LogOtherData | null
): number {
  const inputTokens = getPrimaryInputTokens(log, other)
  return inputTokens > 0
    ? (getCacheReadTokens(log, other) / inputTokens) * 100
    : 0
}

function getBillableInputTokens(
  log: UsageLog,
  other: LogOtherData | null
): number {
  const inputTokens = getPrimaryInputTokens(log, other)
  const cacheTokens =
    getCacheReadTokens(log, other) + getCacheWriteTokens(log, other)

  if (inputTokens <= 0 || cacheTokens <= 0) return inputTokens
  return inputTokens >= cacheTokens ? inputTokens - cacheTokens : inputTokens
}

function getCacheWriteBreakdown(log: UsageLog, other: LogOtherData | null) {
  const cacheCreationTokens = toPositiveNumber(other?.cache_creation_tokens)
  const cacheCreationTokens5m = toPositiveNumber(
    other?.cache_creation_tokens_5m
  )
  const cacheCreationTokens1h = toPositiveNumber(
    other?.cache_creation_tokens_1h
  )
  const splitCacheCreationTokens = cacheCreationTokens5m + cacheCreationTokens1h
  const fallbackCacheWriteTokens = toPositiveNumber(log.cache_write_tokens)

  if (splitCacheCreationTokens > 0) {
    return {
      legacyTokens: Math.max(cacheCreationTokens - splitCacheCreationTokens, 0),
      tokens5m: cacheCreationTokens5m,
      tokens1h: cacheCreationTokens1h,
    }
  }

  return {
    legacyTokens: cacheCreationTokens || fallbackCacheWriteTokens,
    tokens5m: 0,
    tokens1h: 0,
  }
}

function quotaToUSD(quota: number | undefined): number | undefined {
  if (quota == null || !Number.isFinite(quota)) return undefined
  const { config } = getCurrencyDisplay()
  return quota / config.quotaPerUnit
}

type TieredPriceEntries = NonNullable<
  ReturnType<typeof getTieredBillingSummary>
>['priceEntries']

function hasTieredPriceField(
  priceEntries: TieredPriceEntries,
  field: string
): boolean {
  return priceEntries.some((entry) => entry.field === field)
}

function getTieredUnitPrice(
  priceEntries: TieredPriceEntries,
  field: string
): number | undefined {
  return priceEntries.find((entry) => entry.field === field)?.price
}

interface CostDetail {
  serviceTier: string
  billingMode?: string
  matchedTier?: string
  crossedTier?: boolean
  originalAmount?: number
  inputAmount?: number
  outputAmount?: number
  inputUnitPrice?: number
  outputUnitPrice?: number
  cacheReadAmount?: number
  cacheWriteAmount?: number
  cacheReadUnitPrice?: number
  cacheWriteUnitPrice?: number | null
  cacheWriteUnitPrice5m?: number | null
  cacheWriteUnitPrice1h?: number | null
  extraAmounts?: Array<{
    label: string
    amount: number
    unitPrice: number
  }>
}

function buildCostDetail(
  log: UsageLog,
  other: LogOtherData | null,
  originalQuota: number | undefined
): CostDetail {
  const serviceTier = getServiceTierLabel(other) || ''

  if (other?.billing_mode === 'tiered_expr') {
    const tieredSummary = getTieredBillingSummary(other)
    const priceEntries = tieredSummary?.priceEntries ?? []
    const inputUnitPrice = getTieredUnitPrice(priceEntries, 'inputPrice')
    const outputUnitPrice = getTieredUnitPrice(priceEntries, 'outputPrice')
    const cacheReadUnitPrice = getTieredUnitPrice(
      priceEntries,
      'cacheReadPrice'
    )
    const cacheWriteUnitPrice = getTieredUnitPrice(
      priceEntries,
      'cacheCreatePrice'
    )
    const cacheWriteUnitPrice1h = getTieredUnitPrice(
      priceEntries,
      'cacheCreate1hPrice'
    )

    const totalInputTokens = toPositiveNumber(
      other.input_tokens_total || log.prompt_tokens
    )
    const cacheReadTokens = getCacheReadTokens(log, other)
    const cacheWriteBreakdown = getCacheWriteBreakdown(log, other)
    const cacheWriteTokens =
      cacheWriteBreakdown.legacyTokens +
      cacheWriteBreakdown.tokens5m +
      cacheWriteBreakdown.tokens1h
    const imageTokens = toPositiveNumber(other.image_output)
    const audioInputTokens = toPositiveNumber(other.audio_input_token_count)
    let inputTokens = totalInputTokens

    if (hasTieredPriceField(priceEntries, 'cacheReadPrice')) {
      inputTokens -= cacheReadTokens
    }
    if (
      hasTieredPriceField(priceEntries, 'cacheCreatePrice') ||
      hasTieredPriceField(priceEntries, 'cacheCreate1hPrice')
    ) {
      inputTokens -= cacheWriteTokens
    }
    if (hasTieredPriceField(priceEntries, 'imagePrice')) {
      inputTokens -= imageTokens
    }
    if (hasTieredPriceField(priceEntries, 'audioInputPrice')) {
      inputTokens -= audioInputTokens
    }
    inputTokens = Math.max(inputTokens, 0)

    const outputTokens = toPositiveNumber(log.completion_tokens)
    const inputAmount =
      inputUnitPrice == null
        ? undefined
        : (inputTokens / 1_000_000) * inputUnitPrice
    const outputAmount =
      outputUnitPrice == null
        ? undefined
        : (outputTokens / 1_000_000) * outputUnitPrice
    const cacheReadAmount =
      cacheReadUnitPrice == null
        ? undefined
        : (cacheReadTokens / 1_000_000) * cacheReadUnitPrice
    const cacheWriteAmount =
      (cacheWriteBreakdown.legacyTokens / 1_000_000) *
        (cacheWriteUnitPrice ?? 0) +
      (cacheWriteBreakdown.tokens5m / 1_000_000) * (cacheWriteUnitPrice ?? 0) +
      (cacheWriteBreakdown.tokens1h / 1_000_000) *
        (cacheWriteUnitPrice1h ?? cacheWriteUnitPrice ?? 0)

    const extraAmounts = priceEntries
      .filter(
        (entry) =>
          ![
            'inputPrice',
            'outputPrice',
            'cacheReadPrice',
            'cacheCreatePrice',
            'cacheCreate1hPrice',
          ].includes(entry.field)
      )
      .map((entry) => {
        const tokens =
          entry.field === 'imagePrice'
            ? imageTokens
            : entry.field === 'audioInputPrice'
              ? audioInputTokens
              : 0
        return {
          label: entry.shortLabel,
          amount: (tokens / 1_000_000) * entry.price,
          unitPrice: entry.price,
        }
      })
      .filter((entry) => entry.amount > 0)

    const calculatedOriginalAmount =
      [inputAmount, outputAmount, cacheReadAmount, cacheWriteAmount]
        .filter((amount): amount is number => amount != null)
        .reduce((sum, amount) => sum + amount, 0) +
      extraAmounts.reduce((sum, entry) => sum + entry.amount, 0)

    return {
      billingMode: 'tiered_expr',
      matchedTier:
        other.matched_tier || other.estimated_tier || tieredSummary?.tier.label,
      crossedTier: other.tiered_crossed_tier,
      inputAmount,
      outputAmount,
      cacheReadAmount,
      cacheWriteAmount: cacheWriteAmount > 0 ? cacheWriteAmount : undefined,
      inputUnitPrice,
      outputUnitPrice,
      cacheReadUnitPrice,
      cacheWriteUnitPrice:
        cacheWriteBreakdown.tokens1h > 0 ? null : cacheWriteUnitPrice,
      cacheWriteUnitPrice5m:
        cacheWriteBreakdown.tokens5m > 0 ? cacheWriteUnitPrice : null,
      cacheWriteUnitPrice1h:
        cacheWriteBreakdown.tokens1h > 0 ? cacheWriteUnitPrice1h : null,
      extraAmounts,
      originalAmount: quotaToUSD(originalQuota) ?? calculatedOriginalAmount,
      serviceTier,
    }
  }

  const modelPrice = Number(other?.model_price)
  if (Number.isFinite(modelPrice) && modelPrice !== -1) {
    return { originalAmount: modelPrice, serviceTier }
  }

  const modelRatio = Number(other?.model_ratio)
  if (!Number.isFinite(modelRatio)) {
    return { serviceTier }
  }

  const completionRatio = Number(other?.completion_ratio || 0)
  const cacheRatio = Number(other?.cache_ratio || 1)
  const cacheCreationRatio = Number(other?.cache_creation_ratio || 1)
  const cacheCreationRatio5m = Number(
    other?.cache_creation_ratio_5m || cacheCreationRatio
  )
  const cacheCreationRatio1h = Number(
    other?.cache_creation_ratio_1h || cacheCreationRatio
  )
  const inputUnitPrice = modelRatio * 2.0
  const outputUnitPrice = inputUnitPrice * completionRatio
  const cacheReadUnitPrice = inputUnitPrice * cacheRatio
  const cacheWriteUnitPrice = inputUnitPrice * cacheCreationRatio
  const cacheWriteUnitPrice5m = inputUnitPrice * cacheCreationRatio5m
  const cacheWriteUnitPrice1h = inputUnitPrice * cacheCreationRatio1h
  const inputTokens = getBillableInputTokens(log, other)
  const outputTokens = toPositiveNumber(log.completion_tokens)
  const cacheReadTokens = getCacheReadTokens(log, other)
  const cacheWriteBreakdown = getCacheWriteBreakdown(log, other)
  const inputAmount = (inputTokens / 1_000_000) * inputUnitPrice
  const outputAmount = (outputTokens / 1_000_000) * outputUnitPrice
  const cacheReadAmount = (cacheReadTokens / 1_000_000) * cacheReadUnitPrice
  const cacheWriteAmount =
    (cacheWriteBreakdown.legacyTokens / 1_000_000) * cacheWriteUnitPrice +
    (cacheWriteBreakdown.tokens5m / 1_000_000) * cacheWriteUnitPrice5m +
    (cacheWriteBreakdown.tokens1h / 1_000_000) * cacheWriteUnitPrice1h
  const originalAmount =
    inputAmount + outputAmount + cacheReadAmount + cacheWriteAmount

  return {
    inputAmount,
    outputAmount,
    inputUnitPrice,
    outputUnitPrice,
    cacheReadAmount,
    cacheWriteAmount,
    cacheReadUnitPrice,
    cacheWriteUnitPrice:
      cacheWriteBreakdown.tokens5m > 0 || cacheWriteBreakdown.tokens1h > 0
        ? null
        : cacheWriteUnitPrice,
    cacheWriteUnitPrice5m:
      cacheWriteBreakdown.tokens5m > 0 ? cacheWriteUnitPrice5m : null,
    cacheWriteUnitPrice1h:
      cacheWriteBreakdown.tokens1h > 0 ? cacheWriteUnitPrice1h : null,
    originalAmount,
    serviceTier,
  }
}

function formatCostAmount(amount: number | undefined): string {
  if (amount == null || !Number.isFinite(amount)) return '-'
  return formatBillingCurrencyFromUSD(amount, {
    digitsLarge: 4,
    digitsSmall: 6,
    abbreviate: false,
  })
}

function formatUnitPrice(amount: number | undefined | null): string {
  if (amount == null || !Number.isFinite(amount)) return '-'
  return `${formatBillingCurrencyFromUSD(amount, {
    digitsLarge: 4,
    digitsSmall: 6,
    abbreviate: false,
  })}/M`
}

export function buildDetailSegments(
  log: UsageLog,
  other: LogOtherData | null,
  t: (key: string, opts?: Record<string, unknown>) => string
): DetailSegment[] {
  if (log.type === LOG_TYPE_ENUM.PENDING) {
    if (log.status === 'queued')
      return [{ text: t('usageLogs.queued'), muted: true }]
    return [{ text: t('usageLogs.inProgress'), muted: true }]
  }
  if (log.type === 6) {
    return [{ text: t('Async task refund') }]
  }

  if (log.type !== 2) return []

  const isViolation = isViolationFeeLog(other)
  if (isViolation) {
    const segments: DetailSegment[] = []
    segments.push({ text: t('Violation Fee'), danger: true })
    if (other?.violation_fee_code) {
      segments.push({
        text: other.violation_fee_code,
        muted: true,
      })
    }
    segments.push({
      text: `${t('Fee')}: ${formatLogQuota(other?.fee_quota ?? log.quota)}`,
      muted: true,
    })
    return segments
  }

  if (!other) return []

  const segments: DetailSegment[] = []

  const priceOpts = { digitsLarge: 4, digitsSmall: 6, abbreviate: false }
  const formatPrice = (price: number) =>
    `${formatBillingCurrencyFromUSD(price, priceOpts)}/M`
  const formatPriceCompact = (price: number) =>
    formatBillingCurrencyFromUSD(price, priceOpts)
  const formatPriceList = (prices: string[], showUnit: boolean) => {
    const text = prices.join(' / ')
    return showUnit ? `${text}/M` : text
  }
  const isTieredExpr = other.billing_mode === 'tiered_expr'
  const tieredSummary = getTieredBillingSummary(other)
  const serviceTier = getServiceTierLabel(other)
  let acceleratedTierLabel: string | undefined
  if (serviceTier === 'ultrafast') acceleratedTierLabel = t('Ultrafast')
  if (serviceTier === 'fast') acceleratedTierLabel = t('Fast')
  if (isTieredExpr) {
    if (tieredSummary) {
      const baseEntries = tieredSummary.priceEntries
        .filter((entry) => ['inputPrice', 'outputPrice'].includes(entry.field))
        .map((entry) => formatPriceCompact(entry.price))
      if (baseEntries.length > 0) {
        const tierLabel =
          acceleratedTierLabel || tieredSummary.tier.label || t('Default')
        segments.push({
          text: `${tierLabel} · ${formatPriceList(baseEntries, true)}`,
        })
      }

      const cacheEntries = tieredSummary.priceEntries
        .filter((entry) =>
          ['cacheReadPrice', 'cacheCreatePrice', 'cacheCreate1hPrice'].includes(
            entry.field
          )
        )
        .map((entry) => formatPriceCompact(entry.price))
      if (cacheEntries.length > 0) {
        segments.push({
          text: `${t('Cache')} ${formatPriceList(cacheEntries, false)}`,
          muted: true,
        })
      }

      const otherEntries = tieredSummary.priceEntries
        .filter(
          (entry) =>
            ![
              'inputPrice',
              'outputPrice',
              'cacheReadPrice',
              'cacheCreatePrice',
              'cacheCreate1hPrice',
            ].includes(entry.field)
        )
        .map((entry) => `${t(entry.shortLabel)} ${formatPrice(entry.price)}`)
      if (otherEntries.length > 0) {
        segments.push({
          text: otherEntries.join(' · '),
          muted: true,
        })
      }
    } else {
      segments.push({
        text: `${t('Dynamic Pricing')} · ${t('No matching results')}`,
        muted: true,
      })
    }
  } else {
    const isPerCall = isPerCallBilling(other.model_price)
    if (isPerCall) {
      segments.push({
        text: `${t('Per-call')} · ${formatBillingCurrencyFromUSD(other.model_price, priceOpts)}`,
      })
    } else if (other.model_ratio != null) {
      const inputPriceUSD = other.model_ratio * 2.0
      const baseEntries = [formatPriceCompact(inputPriceUSD)]
      if (other.completion_ratio != null) {
        baseEntries.push(
          formatPriceCompact(inputPriceUSD * other.completion_ratio)
        )
      }
      segments.push({
        text: `${acceleratedTierLabel || t('Standard')} · ${formatPriceList(baseEntries, true)}`,
      })

      if (hasAnyCacheTokens(other)) {
        const cacheEntries = [
          other.cache_ratio != null && other.cache_ratio !== 1
            ? formatPriceCompact(inputPriceUSD * other.cache_ratio)
            : null,
          other.cache_creation_ratio != null && other.cache_creation_ratio !== 1
            ? formatPriceCompact(inputPriceUSD * other.cache_creation_ratio)
            : null,
          other.cache_creation_ratio_1h != null &&
          other.cache_creation_ratio_1h !== 0
            ? formatPriceCompact(inputPriceUSD * other.cache_creation_ratio_1h)
            : null,
        ].filter(Boolean) as string[]

        if (cacheEntries.length > 0) {
          segments.push({
            text: `${t('Cache')} ${formatPriceList(cacheEntries, false)}`,
            muted: true,
          })
        }
      }
    } else {
      const userGroupRatio = other.user_group_ratio
      const isUserGroup =
        userGroupRatio != null &&
        Number.isFinite(userGroupRatio) &&
        userGroupRatio !== -1
      const effectiveRatio = getGroupRatioValue(other) ?? other.group_ratio
      const ratioLabel = isUserGroup
        ? t('User Exclusive Ratio')
        : t('Group Ratio')

      if (effectiveRatio != null && Number.isFinite(effectiveRatio)) {
        segments.push({
          text: `${ratioLabel} ${formatRatioCompact(effectiveRatio)}x`,
        })
      }
    }
  }

  if (other.is_system_prompt_overwritten) {
    segments.push({
      text: t('System Prompt Override'),
      danger: true,
    })
  }

  return segments
}

export function useCommonLogsColumns(isAdmin: boolean): ColumnDef<UsageLog>[] {
  const { t } = useTranslation()
  return useMemo(() => createCommonLogsColumns(isAdmin, t), [isAdmin, t])
}

function createCommonLogsColumns(
  isAdmin: boolean,
  t: ReturnType<typeof useTranslation>['t']
): ColumnDef<UsageLog>[] {
  const sessionKeyColumn: ColumnDef<UsageLog> = {
    id: 'session_key',
    header: ({ column }) => (
      <DataTableColumnHeader column={column} title={t('Session Key')} />
    ),
    cell: function SessionKeyCell({ row }) {
      const log = row.original
      if (!isDisplayableLogType(log.type)) return null

      const other = parseLogOther(log.other)
      const affinity = other?.admin_info?.channel_affinity
      const sessionKeyInfo = getUsageLogSessionKeyInfo(
        other?.admin_info?.session_key,
        affinity
      )
      const sessionKey = getChannelAffinitySessionKey(sessionKeyInfo)
      const displayKey = formatChannelAffinitySessionKey(sessionKey)

      if (!displayKey) {
        return <span className='text-muted-foreground/40 text-xs'>—</span>
      }

      return (
        <TooltipProvider delay={300}>
          <Tooltip>
            <TooltipTrigger render={<div className='max-w-[120px]' />}>
              <StatusBadge
                label={displayKey}
                icon={Sparkles}
                copyText={sessionKey}
                size='sm'
                variant='amber'
                className='max-w-full rounded-md font-mono'
              />
            </TooltipTrigger>
            <TooltipContent side='top' className='max-w-xs text-xs'>
              <div className='flex flex-col gap-1'>
                <p className='font-medium'>{t('Session Key')}</p>
                <p className='break-all whitespace-pre-wrap'>
                  {t('Session Key')}: {sessionKey}
                </p>
                {sessionKeyInfo?.key_fp && (
                  <p>
                    {t('Key Fingerprint')}: {sessionKeyInfo.key_fp}
                  </p>
                )}
                {sessionKeyInfo?.rule_name && (
                  <p>
                    {t('Rule')}: {sessionKeyInfo.rule_name}
                  </p>
                )}
                {(sessionKeyInfo?.key_source ||
                  sessionKeyInfo?.key_path ||
                  sessionKeyInfo?.key_key) && (
                  <p>
                    {t('Source')}:{' '}
                    {[
                      sessionKeyInfo.key_source,
                      sessionKeyInfo.key_path || sessionKeyInfo.key_key,
                    ]
                      .filter(Boolean)
                      .join(':')}
                  </p>
                )}
              </div>
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
      )
    },
    meta: { label: t('Session Key'), mobileHidden: true },
    size: 120,
  }

  const columns: ColumnDef<UsageLog>[] = [
    {
      accessorKey: 'created_at',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Time')} />
      ),
      cell: ({ row }) => {
        const log = row.original
        const timestamp = row.getValue('created_at') as number
        const config = getLogTypeConfig(log.type, log.status)
        const compaction = getLogCompactionLabel(parseLogOther(log.other), t)

        return (
          <div className='flex flex-col gap-0.5'>
            <span className='font-mono text-xs tabular-nums'>
              {formatTimestampToDate(timestamp)}
            </span>
            <div className='flex flex-wrap items-center gap-1'>
              <StatusBadge
                label={t(config.label)}
                variant={config.color as StatusBadgeProps['variant']}
                size='sm'
                copyable={false}
              />
              {compaction && (
                <StatusBadge
                  label={compaction}
                  variant='info'
                  copyable={false}
                />
              )}
            </div>
          </div>
        )
      },
      filterFn: (row, _id, value) => {
        if (!Array.isArray(value) || value.length === 0) return true
        if (value.includes(LOG_TYPE_ALL_VALUE)) return true
        return value.includes(String(row.original.type))
      },
      enableHiding: false,
      meta: { label: t('Time') },
    },
  ]

  if (isAdmin) {
    columns.push(
      {
        id: 'channel',
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t('Channel')} />
        ),
        cell: function ChannelCell({ row }) {
          const { sensitiveVisible, setAffinityTarget, setAffinityDialogOpen } =
            useUsageLogsContext()
          const log = row.original

          if (!isDisplayableLogType(log.type)) return null

          const other = parseLogOther(log.other)
          const affinity = other?.admin_info?.channel_affinity
          const useChannel = other?.admin_info?.use_channel
          const channelChain =
            useChannel && useChannel.length > 0
              ? useChannel.join(' → ')
              : undefined
          const channelDisplay = log.channel_name
            ? `${log.channel_name} #${log.channel}`
            : `#${log.channel}`
          const channelIdDisplay = `#${log.channel}`
          const channelName = sensitiveVisible ? log.channel_name : '••••'

          return (
            <TooltipProvider>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <div className='flex max-w-[160px] flex-col gap-0.5' />
                  }
                >
                  <div className='relative inline-flex w-fit'>
                    <StatusBadge
                      label={channelIdDisplay}
                      autoColor={String(log.channel)}
                      copyText={String(log.channel)}
                      size='sm'
                      className='font-mono'
                    />
                    {affinity && (
                      <button
                        type='button'
                        className='absolute -top-1 -right-1 leading-none text-amber-500'
                        onClick={(e) => {
                          e.stopPropagation()
                          setAffinityTarget({
                            rule_name: affinity.rule_name || '',
                            using_group:
                              affinity.using_group ||
                              affinity.selected_group ||
                              '',
                            key_hint: affinity.key_hint || '',
                            key_fp: affinity.key_fp || '',
                          })
                          setAffinityDialogOpen(true)
                        }}
                      >
                        <Sparkles className='size-3 fill-current' />
                      </button>
                    )}
                  </div>
                  {log.channel_name && (
                    <span className='text-muted-foreground/70 truncate text-[11px]'>
                      {channelName}
                    </span>
                  )}
                </TooltipTrigger>
                <TooltipContent>
                  <div className='space-y-1'>
                    <p>
                      {sensitiveVisible ? channelDisplay : channelIdDisplay}
                    </p>
                    {channelChain && (
                      <p className='text-muted-foreground text-xs'>
                        {t('Chain')}: {channelChain}
                      </p>
                    )}
                    {affinity && (
                      <div className='border-t pt-1 text-xs'>
                        <p className='font-medium'>{t('Channel Affinity')}</p>
                        <p>
                          {t('Rule')}: {affinity.rule_name || '-'}
                        </p>
                        <p>
                          {t('Group')}:{' '}
                          {sensitiveVisible
                            ? affinity.using_group ||
                              affinity.selected_group ||
                              '-'
                            : '••••'}
                        </p>
                      </div>
                    )}
                  </div>
                </TooltipContent>
              </Tooltip>
            </TooltipProvider>
          )
        },
        meta: { label: t('Channel'), mobileHidden: true },
      },
      {
        id: 'upstream_account',
        header: ({ column }) => (
          <DataTableColumnHeader
            column={column}
            title={t('usageLogs.upstreamAccount')}
          />
        ),
        cell: function UpstreamAccountCell({ row }) {
          const { sensitiveVisible } = useUsageLogsContext()
          const label = getLogUpstreamAccountLabel(
            row.original.upstream_account,
            sensitiveVisible
          )
          if (!label) return null
          return (
            <span
              className='block max-w-40 truncate text-xs font-medium'
              title={label}
            >
              {label}
            </span>
          )
        },
        meta: { label: t('usageLogs.upstreamAccount') },
        size: 132,
      },
      {
        id: 'user',
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t('User')} />
        ),
        cell: function UserCell({ row }) {
          const { sensitiveVisible, setSelectedUserId, setUserInfoDialogOpen } =
            useUsageLogsContext()
          const log = row.original

          const displayName = getLogUserName(log)
          if (!displayName) return null
          const qqAvatarUrl = sensitiveVisible
            ? getQQAvatarUrl(log.qq_id)
            : undefined

          return (
            <button
              type='button'
              className='flex max-w-full items-center gap-1.5 text-left'
              onClick={(e) => {
                e.stopPropagation()
                setSelectedUserId(log.user_id)
                setUserInfoDialogOpen(true)
              }}
            >
              <Avatar className='ring-border/60 size-6 ring-1'>
                {qqAvatarUrl && (
                  <AvatarImage src={qqAvatarUrl} alt={displayName} />
                )}
                <AvatarFallback
                  className={cn(
                    'text-[11px] font-semibold',
                    !sensitiveVisible && 'bg-muted text-muted-foreground'
                  )}
                  style={
                    sensitiveVisible
                      ? getUserAvatarStyle(displayName)
                      : undefined
                  }
                >
                  {sensitiveVisible ? getUserAvatarFallback(displayName) : '•'}
                </AvatarFallback>
              </Avatar>
              <TooltipProvider delay={300}>
                <Tooltip>
                  <TooltipTrigger
                    render={
                      <span className='text-muted-foreground max-w-[100px] truncate text-sm hover:underline' />
                    }
                  >
                    {sensitiveVisible ? displayName : '••••'}
                  </TooltipTrigger>
                  {sensitiveVisible && displayName.length > 6 && (
                    <TooltipContent side='top'>{displayName}</TooltipContent>
                  )}
                </Tooltip>
              </TooltipProvider>
            </button>
          )
        },
        meta: { label: t('User') },
      },
      sessionKeyColumn,
      {
        id: 'request_id',
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t('Request')} />
        ),
        cell: function RequestIdCell({ row }) {
          const { setRequestDetailRequestId, setRequestDetailDialogOpen } =
            useUsageLogsContext()
          const requestId = row.original.request_id

          if (!requestId) {
            return <span className='text-muted-foreground/40 text-xs'>—</span>
          }

          return (
            <div className='flex max-w-[180px] items-center gap-1.5'>
              <StatusBadge
                label={formatCompactId(requestId)}
                copyText={requestId}
                size='sm'
                variant='neutral'
                className='max-w-[140px] min-w-0 rounded-md font-mono'
              />
              <TooltipProvider delay={300}>
                <Tooltip>
                  <TooltipTrigger
                    render={
                      <Button
                        type='button'
                        variant='ghost'
                        size='icon'
                        className='size-6 shrink-0'
                        onClick={(event) => {
                          event.stopPropagation()
                          setRequestDetailRequestId(requestId)
                          setRequestDetailDialogOpen(true)
                        }}
                      />
                    }
                  >
                    <FileText className='size-3.5' aria-hidden='true' />
                  </TooltipTrigger>
                  <TooltipContent side='top'>
                    {t('Request Details')}
                  </TooltipContent>
                </Tooltip>
              </TooltipProvider>
            </div>
          )
        },
        meta: { label: t('Request'), mobileHidden: true },
        size: 170,
      }
    )
  }

  if (!isAdmin) columns.push(sessionKeyColumn)

  columns.push({
    id: 'request_body',
    header: ({ column }) => (
      <DataTableColumnHeader column={column} title={t('请求体')} />
    ),
    cell: ({ row }) => {
      if (!isDisplayableLogType(row.original.type)) return null
      return <RequestBodyCell other={parseLogOther(row.original.other)} />
    },
    meta: { label: t('请求体') },
    size: 152,
  })

  columns.push({
    accessorKey: 'token_name',
    header: ({ column }) => (
      <DataTableColumnHeader column={column} title={t('Token')} />
    ),
    cell: function TokenNameCell({ row }) {
      const { t } = useTranslation()
      const { sensitiveVisible } = useUsageLogsContext()
      const log = row.original
      if (!isDisplayableLogType(log.type)) return null

      const tokenName = log.token_name
      if (!tokenName) return null

      const other = parseLogOther(log.other)
      const displayName = sensitiveVisible ? tokenName : '••••'
      const group = log.group || other?.group

      const subscriptionPricing =
        other?.subscription_model_ratio != null
          ? getLogGroupPricing(other)
          : undefined
      const groupRatio =
        subscriptionPricing?.effective ?? getGroupRatioValue(other)
      const combinationGroup = other?.group_combination
      const combinationLabel = t('usageLogs.routedFromGroup', {
        group: sensitiveVisible ? combinationGroup : '••••',
      })

      return (
        <div className='flex max-w-[200px] flex-col gap-1'>
          <TooltipProvider delay={300}>
            <Tooltip>
              <TooltipTrigger render={<div className='max-w-full' />}>
                <StatusBadge
                  label={displayName}
                  icon={KeyRound}
                  copyText={sensitiveVisible ? tokenName : undefined}
                  size='sm'
                  className='border-border/60 bg-muted/30 text-foreground max-w-full overflow-hidden rounded-md border px-1.5 py-0.5 font-mono'
                />
              </TooltipTrigger>
              {sensitiveVisible && tokenName.length > 16 && (
                <TooltipContent side='top' className='max-w-xs break-all'>
                  {tokenName}
                </TooltipContent>
              )}
            </Tooltip>
          </TooltipProvider>
          {(group || groupRatio != null) && (
            <div className='text-muted-foreground/70 flex min-w-0 items-center gap-1.5 text-[11px]'>
              {group && sensitiveVisible && (
                <GroupRoutePopover
                  group={group}
                  model={log.model_name}
                  other={other}
                  billed={
                    log.type === LOG_TYPE_ENUM.CONSUME &&
                    !isViolationFeeLog(other)
                  }
                  isAdmin={isAdmin}
                />
              )}
              {group && !sensitiveVisible && <span>••••</span>}
              {group && combinationGroup && (
                <TooltipProvider delay={300}>
                  <Tooltip>
                    <TooltipTrigger
                      className='text-muted-foreground inline-flex size-4 shrink-0 cursor-help items-center justify-center'
                      aria-label={combinationLabel}
                    >
                      <HugeiconsIcon
                        icon={Layers01Icon}
                        size={12}
                        aria-hidden='true'
                      />
                    </TooltipTrigger>
                    <TooltipContent side='top' className='max-w-xs break-all'>
                      {combinationLabel}
                    </TooltipContent>
                  </Tooltip>
                </TooltipProvider>
              )}
              {groupRatio != null && (
                <RatioBadge
                  ratio={subscriptionPricing?.original}
                  displayRatio={groupRatio}
                  timed={other?.timed_group_ratio}
                  subscriptionRatio={subscriptionPricing?.subscription}
                  className='h-4.5 text-[11px]'
                />
              )}
            </div>
          )}
        </div>
      )
    },
    meta: { label: t('Token') },
    size: 160,
  })

  columns.push(
    {
      accessorKey: 'model_name',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Model')} />
      ),
      cell: function ModelCell({ row }) {
        const log = row.original
        if (!isDisplayableLogType(log.type)) return null

        const other = parseLogOther(log.other)
        const modelInfo = formatModelName(log)

        return (
          <div className='flex max-w-[220px] items-center gap-1'>
            <ModelBadge
              modelName={modelInfo.name}
              actualModel={modelInfo.actualModel}
            />
            {renderFastModeIcon(other, t)}
          </div>
        )
      },
      meta: { label: t('Model'), mobileTitle: true },
    },

    {
      id: 'reasoning_effort',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Reasoning Effort')} />
      ),
      cell: ({ row }) => {
        const log = row.original
        if (!isDisplayableLogType(log.type)) return null

        const other = parseLogOther(log.other)
        const effort = other?.reasoning_effort
        if (!effort)
          return <span className='text-muted-foreground'>{t('未记录')}</span>

        return (
          <div className='flex items-center gap-1'>
            <ReasoningEffortBadge effort={effort} />
            {other?.reasoning_effort_auto && <ReasoningEffortAutoIcon />}
          </div>
        )
      },
      meta: { label: t('Reasoning Effort'), mobileHidden: true },
    },

    {
      accessorKey: 'use_time',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Timing')} />
      ),
      cell: ({ row }) => {
        const log = row.original
        if (!isTimingLogType(log.type)) return null
        if (log.type === LOG_TYPE_ENUM.PENDING)
          return <PendingLogTiming startedAt={log.created_at} />

        const useTime = row.getValue('use_time') as number
        const other = parseLogOther(log.other)
        const frt = other?.frt
        const tokensPerSecond =
          useTime > 0 && log.completion_tokens > 0
            ? log.completion_tokens / useTime
            : null
        const timeVariant = getResponseTimeColor(useTime, log.completion_tokens)
        const frtVariant = frt ? getFirstResponseTimeColor(frt / 1000) : null
        const streamStatus = other?.stream_status
        const hasStreamError =
          log.is_stream && streamStatus && streamStatus.status !== 'ok'

        return (
          <div className='flex flex-col gap-1'>
            <div className='flex items-center gap-1.5 whitespace-nowrap'>
              <TooltipProvider>
                <Tooltip>
                  <TooltipTrigger
                    render={
                      <StatusBadge
                        label={formatUseTime(useTime)}
                        variant={timeVariant as StatusBadgeProps['variant']}
                        size='sm'
                        copyable={false}
                        className='font-mono'
                      />
                    }
                  />
                  <TooltipContent>{t('Duration')}</TooltipContent>
                </Tooltip>
              </TooltipProvider>
              {log.is_stream &&
                (frt != null && frt > 0 ? (
                  <TooltipProvider>
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <StatusBadge
                            label={formatUseTime(frt / 1000)}
                            variant={frtVariant as StatusBadgeProps['variant']}
                            size='sm'
                            copyable={false}
                            className='font-mono'
                          />
                        }
                      />
                      <TooltipContent>TTFT</TooltipContent>
                    </Tooltip>
                  </TooltipProvider>
                ) : (
                  <StatusBadge
                    label='N/A'
                    variant='neutral'
                    size='sm'
                    copyable={false}
                  />
                ))}
            </div>
            <div className='flex items-center gap-1 text-[11px]'>
              <span className='text-muted-foreground/60'>
                {getLogRequestModeLabel(log.is_stream, other, t)}
                {tokensPerSecond != null && (
                  <>
                    {' · '}
                    <span
                      className={cn(
                        'font-mono tabular-nums',
                        tokensPerSecond >= 30
                          ? 'text-success'
                          : tokensPerSecond >= 15
                            ? 'text-warning'
                            : 'text-destructive'
                      )}
                    >
                      {tokensPerSecond.toFixed(1)}
                    </span>
                    {' t/s'}
                  </>
                )}
              </span>
              {hasStreamError && (
                <TooltipProvider>
                  <Tooltip>
                    <TooltipTrigger
                      render={
                        <CircleAlert className='text-muted-foreground size-3' />
                      }
                    />
                    <TooltipContent>
                      <div className='space-y-0.5 text-xs'>
                        <p>
                          {t('Stream Status')}:{' '}
                          {t(getLogTypeConfig(log.type, log.status).label)}
                        </p>
                        <p>{streamStatus.end_reason || 'unknown'}</p>
                        {(streamStatus.error_count ?? 0) > 0 && (
                          <p>
                            {t('Soft Errors')}: {streamStatus.error_count}
                          </p>
                        )}
                        {streamStatus.end_error && (
                          <p>{streamStatus.end_error}</p>
                        )}
                      </div>
                    </TooltipContent>
                  </Tooltip>
                </TooltipProvider>
              )}
            </div>
          </div>
        )
      },
      meta: { label: t('Timing'), mobileHidden: true },
    },

    {
      accessorKey: 'prompt_tokens',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title='Tokens' />
      ),
      cell: ({ row }) => {
        const log = row.original
        if (!isDisplayableLogType(log.type)) return null

        const other = parseLogOther(log.other)

        const inputTokens = getPrimaryInputTokens(log, other)
        const outputTokens = toPositiveNumber(log.completion_tokens)
        const cacheReadTokens = getCacheReadTokens(log, other)
        const cacheWriteTokens = getCacheWriteTokens(log, other)
        const totalTokens = inputTokens + outputTokens

        if (totalTokens + cacheReadTokens + cacheWriteTokens === 0) {
          return <span className='text-muted-foreground text-xs'>-</span>
        }

        return (
          <TooltipProvider>
            <Tooltip>
              <TooltipTrigger
                render={
                  <div className='flex flex-col gap-0.5 font-mono text-xs tabular-nums' />
                }
              >
                <div className='flex items-center gap-2 font-medium'>
                  <span className='inline-flex items-center gap-1'>
                    <Upload className='text-muted-foreground size-3' />
                    {formatTokenCount(inputTokens)}
                  </span>
                  <span className='inline-flex items-center gap-1'>
                    <Download className='text-muted-foreground size-3' />
                    {formatTokenCount(outputTokens)}
                  </span>
                </div>
                {(cacheReadTokens > 0 || cacheWriteTokens > 0) && (
                  <div className='text-muted-foreground/60 flex items-center gap-2 text-[11px]'>
                    {cacheReadTokens > 0 && (
                      <span
                        className='inline-flex items-center gap-1'
                        aria-label={`${t('Cache Read')}: ${formatTokenCount(cacheReadTokens)}`}
                      >
                        <Package className='size-3' aria-hidden='true' />
                        {formatTokenCount(cacheReadTokens)}
                      </span>
                    )}
                    {cacheWriteTokens > 0 && (
                      <span
                        className='inline-flex items-center gap-1'
                        aria-label={`${t('Cache Write')}: ${formatTokenCount(cacheWriteTokens)}`}
                      >
                        <SquarePen className='size-3' aria-hidden='true' />
                        {formatTokenCount(cacheWriteTokens)}
                      </span>
                    )}
                  </div>
                )}
              </TooltipTrigger>
              <TooltipContent className={DETAIL_TOOLTIP_CONTENT_CLASS}>
                <div className='space-y-1 text-xs'>
                  <p className='text-muted-foreground font-medium'>
                    {t('Token Breakdown')}
                  </p>
                  <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                    <span>{t('Total Input Tokens')}</span>
                    <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                      {formatTokenCount(inputTokens)}
                    </span>
                  </div>
                  <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                    <span>{t('Output Tokens')}</span>
                    <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                      {formatTokenCount(outputTokens)}
                    </span>
                  </div>
                  {cacheReadTokens > 0 && (
                    <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                      <span>{t('Cache Read')}</span>
                      <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                        {formatTokenCount(cacheReadTokens)}
                      </span>
                    </div>
                  )}
                  {cacheWriteTokens > 0 && (
                    <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                      <span>{t('Cache Write')}</span>
                      <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                        {formatTokenCount(cacheWriteTokens)}
                      </span>
                    </div>
                  )}
                  <div
                    className={cn(
                      DETAIL_TOOLTIP_BORDER_ROW_CLASS,
                      'font-medium'
                    )}
                  >
                    <span>{t('Total Tokens')}</span>
                    <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                      {formatTokenCount(totalTokens)}
                    </span>
                  </div>
                </div>
              </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        )
      },
      meta: { label: 'Tokens', mobileHidden: true },
    },

    {
      id: 'cache',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Cache')} />
      ),
      cell: ({ row }) => {
        const log = row.original
        if (!isDisplayableLogType(log.type)) return null

        const other = parseLogOther(log.other)
        const inputTokens = getPrimaryInputTokens(log, other)
        const cacheReadTokens = getCacheReadTokens(log, other)
        const cacheWriteTokens = getCacheWriteTokens(log, other)
        if (inputTokens + cacheReadTokens + cacheWriteTokens === 0) {
          return <span className='text-muted-foreground text-xs'>-</span>
        }

        const cacheHitRate = getCacheHitRate(log, other)
        const cacheHitRateLabel = `${cacheHitRate.toFixed(2)}%`
        let variant: StatusBadgeProps['variant'] = 'neutral'
        if (cacheHitRate >= 80) variant = 'success'
        else if (cacheHitRate > 0) variant = 'warning'

        return (
          <TooltipProvider>
            <Tooltip>
              <TooltipTrigger render={<span className='inline-flex' />}>
                <StatusBadge
                  icon={Package}
                  label={cacheHitRateLabel}
                  variant={variant}
                  copyable={false}
                  aria-label={`${t('usageLogs.cacheHitRate')}: ${cacheHitRateLabel}`}
                  className='font-mono tabular-nums'
                />
              </TooltipTrigger>
              <TooltipContent className={DETAIL_TOOLTIP_CONTENT_CLASS}>
                <div className='flex flex-col gap-1 text-xs'>
                  <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                    <span>{t('usageLogs.cacheHitRate')}</span>
                    <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                      {cacheHitRateLabel}
                    </span>
                  </div>
                  <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                    <span>{t('Total Input Tokens')}</span>
                    <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                      {formatTokenCount(inputTokens)}
                    </span>
                  </div>
                  <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                    <span>{t('Cache Read')}</span>
                    <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                      {formatTokenCount(cacheReadTokens)}
                    </span>
                  </div>
                  <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                    <span>{t('Cache Write')}</span>
                    <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                      {formatTokenCount(cacheWriteTokens)}
                    </span>
                  </div>
                </div>
              </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        )
      },
      meta: { label: t('Cache'), mobileHidden: true },
    },

    {
      accessorKey: 'quota',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Cost')} />
      ),
      cell: ({ row }) => {
        const log = row.original
        if (!isDisplayableLogType(log.type)) return null

        const quota = row.getValue('quota') as number
        if (log.type === LOG_TYPE_ENUM.PENDING)
          return <span className='text-muted-foreground text-xs'>—</span>
        const other = parseLogOther(log.other)
        const isSubscription = other?.billing_source === 'subscription'
        const pricing = getLogGroupPricing(other)
        const costDetail = buildCostDetail(log, other, pricing.originalQuota)
        const tierIcon = renderFastModeIcon(other, t)
        const temporaryUsed =
          log.type === LOG_TYPE_ENUM.CONSUME && !isSubscription
            ? toPositiveNumber(other?.temporary_quota_used)
            : 0
        const temporaryLabel = t('usageLogs.temporaryQuotaUsed')

        const fee = other?.traffic_fee
        const trafficIcon =
          fee && fee.quota > 0 ? (
            <ArrowUpDown
              className='size-3 shrink-0 text-amber-700 dark:text-amber-300'
              role='img'
              aria-label={`${t('usageLogs.trafficFee')}: ${formatLogQuota(fee.quota)}`}
            />
          ) : null
        const costTooltip = (
          <TooltipContent className={DETAIL_TOOLTIP_CONTENT_CLASS}>
            <div className='space-y-1 text-xs'>
              <p className='text-muted-foreground font-medium'>
                {t('Billing Details')}
              </p>
              {costDetail.billingMode === 'tiered_expr' && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Billing Mode')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {t('Expression')}
                  </span>
                </div>
              )}
              {costDetail.matchedTier && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Matched Tier')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {costDetail.matchedTier}
                  </span>
                </div>
              )}
              {costDetail.inputAmount != null && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Input')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {formatCostAmount(costDetail.inputAmount)}
                  </span>
                </div>
              )}
              {costDetail.outputAmount != null && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Output')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {formatCostAmount(costDetail.outputAmount)}
                  </span>
                </div>
              )}
              {toPositiveNumber(costDetail.cacheReadAmount) > 0 && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Cache Read')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {formatCostAmount(costDetail.cacheReadAmount)}
                  </span>
                </div>
              )}
              {toPositiveNumber(costDetail.cacheWriteAmount) > 0 && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Cache Write')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {formatCostAmount(costDetail.cacheWriteAmount)}
                  </span>
                </div>
              )}
              {costDetail.extraAmounts?.map((entry) => (
                <div key={entry.label} className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t(entry.label)}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {formatCostAmount(entry.amount)}
                  </span>
                </div>
              ))}
              {costDetail.inputUnitPrice != null && (
                <div className={DETAIL_TOOLTIP_BORDER_ROW_CLASS}>
                  <span>{t('Input price')}</span>
                  <UnitPriceValue
                    value={formatUnitPrice(costDetail.inputUnitPrice)}
                    tierIcon={tierIcon}
                  />
                </div>
              )}
              {costDetail.outputUnitPrice != null && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Output price')}</span>
                  <UnitPriceValue
                    value={formatUnitPrice(costDetail.outputUnitPrice)}
                    tierIcon={tierIcon}
                  />
                </div>
              )}
              {costDetail.cacheReadUnitPrice != null && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Cache read price')}</span>
                  <UnitPriceValue
                    value={formatUnitPrice(costDetail.cacheReadUnitPrice)}
                    tierIcon={tierIcon}
                  />
                </div>
              )}
              {costDetail.cacheWriteUnitPrice != null && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Cache write price')}</span>
                  <UnitPriceValue
                    value={formatUnitPrice(costDetail.cacheWriteUnitPrice)}
                    tierIcon={tierIcon}
                  />
                </div>
              )}
              {costDetail.cacheWriteUnitPrice5m != null && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Cache create price')}</span>
                  <UnitPriceValue
                    value={formatUnitPrice(costDetail.cacheWriteUnitPrice5m)}
                    tierIcon={tierIcon}
                  />
                </div>
              )}
              {costDetail.cacheWriteUnitPrice1h != null && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Cache create (1h) price')}</span>
                  <UnitPriceValue
                    value={formatUnitPrice(costDetail.cacheWriteUnitPrice1h)}
                    tierIcon={tierIcon}
                  />
                </div>
              )}
              {costDetail.extraAmounts?.map((entry) => (
                <div
                  key={`${entry.label}-price`}
                  className={DETAIL_TOOLTIP_ROW_CLASS}
                >
                  <span>
                    {t(entry.label)} {t('price')}
                  </span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {formatUnitPrice(entry.unitPrice)}
                  </span>
                </div>
              ))}
              {costDetail.serviceTier && (
                <div className={DETAIL_TOOLTIP_BORDER_ROW_CLASS}>
                  <span>{t('Service Tier')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {costDetail.serviceTier}
                  </span>
                </div>
              )}
              {costDetail.serviceTier && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Service Tier Multiplier')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {pricing.serviceTier}x
                  </span>
                </div>
              )}
              {costDetail.crossedTier === true && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('Tier changed after completion')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>{t('Yes')}</span>
                </div>
              )}
              <div
                className={
                  costDetail.serviceTier
                    ? DETAIL_TOOLTIP_ROW_CLASS
                    : DETAIL_TOOLTIP_BORDER_ROW_CLASS
                }
              >
                <span>{t('usageLogs.originalGroupRatio')}</span>
                <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                  {formatRatioLabel(pricing.original)}
                  {other?.timed_group_ratio && (
                    <span className='ml-1 font-sans text-[11px] font-normal text-amber-300 dark:text-amber-700'>
                      ({t('timedRatio.title')})
                    </span>
                  )}
                </span>
              </div>
              {pricing.subscription !== 1 && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('subscriptionModelRatio.title')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {pricing.subscription}x
                  </span>
                </div>
              )}
              {costDetail.originalAmount != null && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span>{t('usageLogs.originalAmount')}</span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {formatCostAmount(costDetail.originalAmount)}
                  </span>
                </div>
              )}
              <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                <span>{t('usageLogs.settlementGroupRatio')}</span>
                <span
                  className={cn(
                    DETAIL_TOOLTIP_VALUE_CLASS,
                    'max-w-[55vw] wrap-anywhere'
                  )}
                >
                  <strong>{pricing.original}</strong>
                  {`×${pricing.subscription}×${pricing.serviceTier}=${pricing.settlement}x`}
                </span>
              </div>
              {fee && fee.quota > 0 && (
                <div className={DETAIL_TOOLTIP_BORDER_ROW_CLASS}>
                  <span className='inline-flex items-center gap-1'>
                    {trafficIcon}
                    {t('usageLogs.trafficFee')}
                  </span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {formatLogQuota(fee.quota)}
                  </span>
                  <span className='text-muted-foreground'>
                    {t('usageLogs.trafficBillable')}
                  </span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {fee.billable_mib} MiB ×{' '}
                    {formatBillingCurrencyFromUSD(fee.usd_per_mib, {
                      digitsLarge: 4,
                      digitsSmall: 6,
                      abbreviate: false,
                    })}
                    /MiB
                  </span>
                </div>
              )}
              <div
                className={cn(DETAIL_TOOLTIP_BORDER_ROW_CLASS, 'font-semibold')}
              >
                <span>{t('usageLogs.settledCost')}</span>
                <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                  {formatLogQuota(quota)}
                </span>
              </div>
              {temporaryUsed > 0 && (
                <div className={DETAIL_TOOLTIP_ROW_CLASS}>
                  <span className='inline-flex items-center gap-1'>
                    <Coins
                      className='size-3 text-teal-600 dark:text-teal-400'
                      aria-hidden='true'
                    />
                    {temporaryLabel}
                  </span>
                  <span className={DETAIL_TOOLTIP_VALUE_CLASS}>
                    {formatLogQuota(temporaryUsed)}
                  </span>
                </div>
              )}
            </div>
          </TooltipContent>
        )

        if (isSubscription) {
          return (
            <TooltipProvider>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <span
                      className='inline-flex cursor-help items-center gap-1'
                      tabIndex={0}
                    />
                  }
                >
                  <StatusBadge
                    label={t('Subscription')}
                    variant='success'
                    size='sm'
                    copyable={false}
                  />
                  {trafficIcon}
                </TooltipTrigger>
                {costTooltip}
              </Tooltip>
            </TooltipProvider>
          )
        }

        return (
          <TooltipProvider>
            <Tooltip>
              <TooltipTrigger
                render={
                  <div
                    tabIndex={0}
                    className='flex cursor-help flex-col gap-0.5 font-mono tabular-nums'
                  />
                }
              >
                <span className='border-border/80 bg-muted/60 inline-flex w-fit items-center gap-1 rounded-md border px-1.5 py-0.5 text-xs font-semibold'>
                  {formatLogQuota(quota)}
                  {trafficIcon}
                  {tierIcon}
                  {temporaryUsed > 0 && (
                    <Coins
                      className='size-3 shrink-0 text-teal-600 dark:text-teal-400'
                      role='img'
                      aria-label={`${temporaryLabel}: ${formatLogQuota(temporaryUsed)}`}
                    />
                  )}
                </span>
              </TooltipTrigger>
              {costTooltip}
            </Tooltip>
          </TooltipProvider>
        )
      },
      meta: { label: t('Cost') },
    },

    {
      accessorKey: 'content',
      header: t('Details'),
      cell: function DetailsCell({ row }) {
        const [dialogOpen, setDialogOpen] = useState(false)
        const log = row.original
        const other = parseLogOther(log.other)

        const segments = buildDetailSegments(log, other, t)
        const primary = segments[0]
        const hasMore = segments.length > 1

        return (
          <>
            <button
              type='button'
              className='group hover:bg-muted/70 focus-visible:ring-ring -mx-1.5 inline-flex max-w-[210px] items-center gap-1.5 rounded-md px-1.5 py-1 text-left text-xs transition-colors focus-visible:ring-2 focus-visible:outline-none'
              onClick={() => setDialogOpen(true)}
              title={t('Click to view full details')}
            >
              {primary ? (
                <>
                  <span
                    className={cn(
                      'min-w-0 truncate leading-snug',
                      primary.muted
                        ? 'text-muted-foreground'
                        : primary.danger
                          ? 'text-destructive font-medium'
                          : 'text-foreground'
                    )}
                  >
                    {primary.text}
                  </span>
                  {hasMore && (
                    <span className='bg-muted text-muted-foreground border-border/70 shrink-0 rounded border px-1 py-0.5 font-mono text-[10px] leading-none font-medium tabular-nums'>
                      +{segments.length - 1}
                    </span>
                  )}
                </>
              ) : log.content ? (
                <span className='text-muted-foreground group-hover:text-foreground min-w-0 truncate transition-colors'>
                  {log.content}
                </span>
              ) : (
                <span className='text-muted-foreground/60'>—</span>
              )}
            </button>
            <DetailsDialog
              log={log}
              isAdmin={isAdmin}
              open={dialogOpen}
              onOpenChange={setDialogOpen}
            />
          </>
        )
      },
      meta: { label: t('Details') },
      size: 180,
      maxSize: 200,
    }
  )

  return columns
}
