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
import type { ReactNode } from 'react'
import {
  AlertTriangle,
  ArrowRight,
  Clock,
  Cloud,
  Coins,
  CreditCard,
  FileText,
  Globe,
  Hash,
  Headphones,
  Info,
  Layers,
  Monitor,
  Receipt,
  RefreshCw,
  RotateCcw,
  Route,
  Server,
  Settings2,
  ShieldCheck,
  Sparkles,
  Tag,
  UserCog,
  Waves,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatBillingCurrencyFromUSD } from '@/lib/currency'
import {
  formatLogQuota,
  formatTimestampToDate,
  formatTokens,
  formatUseTime,
} from '@/lib/format'
import { cn } from '@/lib/utils'
import { useStatus } from '@/hooks/use-status'
import { Badge } from '@/components/ui/badge'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { CopyButton } from '@/components/copy-button'
import { RatioBadge } from '@/components/ratio-badge'
import { StatusBadge, type StatusBadgeProps } from '@/components/status-badge'
import { DynamicPricingBreakdown } from '@/features/pricing/components/dynamic-pricing-breakdown'
import { LOG_TYPE_ENUM } from '../../constants'
import {
  decodeBillingExprB64,
  getFirstResponseTimeColor,
  getLogGroupPricing,
  getParamOverrideActionLabel,
  getResponseTimeColor,
  getServiceTierLabel,
  getTieredBillingSummary,
  hasAnyCacheTokens,
  isViolationFeeLog,
  parseAuditLine,
  parseLogOther,
} from '../../lib/format'
import {
  formatChannelAffinitySessionKey,
  getChannelAffinitySessionKey,
  getLogCompactionLabel,
  getLogRequestModeLabel,
  getLogTypeConfig,
  getLogUserName,
  getUsageLogSessionKeyInfo,
  isPerCallBilling,
  isTimingLogType,
} from '../../lib/utils'
import type { LogOtherData, UsageLog } from '../../types'
import { ModelBadge } from '../model-badge'
import { PendingLogTiming } from '../pending-log-timing'
import { ReasoningEffortAutoIcon } from '../reasoning-effort-auto-icon'
import { ReasoningEffortBadge } from '../reasoning-effort-badge'
import { RequestClientIcon } from '../request-client-icon'
import { useUsageLogsContext } from '../usage-logs-provider'
import { DetailList, DetailRow, DetailSection } from './detail-section'
import { RelayTimingSection } from './relay-timing-section'
import { RequestBodySection } from './request-body-section'
import { RouteSection } from './route-section'

function timingTextColorClass(
  variant: 'success' | 'warning' | 'danger'
): string {
  if (variant === 'success') return 'text-emerald-600 dark:text-emerald-400'
  if (variant === 'warning') return 'text-amber-600 dark:text-amber-400'
  return 'text-rose-600 dark:text-rose-400'
}

interface SummaryMetric {
  id: string
  label: string
  icon: ReactNode
  value: ReactNode
  sublabel?: ReactNode
  wrapSublabel?: boolean
}

function QuotaSplitTooltipContent(props: {
  totalQuota: number
  temporaryQuotaUsed: number
}) {
  const { t } = useTranslation()
  const ordinaryQuota = Math.max(props.totalQuota - props.temporaryQuotaUsed, 0)
  const ordinaryLabel = t('dividend.ordinary', { amount: '' }).trim()

  return (
    <div className='space-y-1 text-xs'>
      <div className='flex items-center justify-between gap-4'>
        <span className='inline-flex items-center gap-1'>
          <Coins className='size-3 text-teal-400' aria-hidden='true' />
          {t('dividend.balance')}
        </span>
        <span className='font-mono font-medium tabular-nums'>
          {formatLogQuota(props.temporaryQuotaUsed)}
        </span>
      </div>
      <div className='flex items-center justify-between gap-4'>
        <span className='opacity-85'>{ordinaryLabel}</span>
        <span className='font-mono font-medium tabular-nums'>
          {formatLogQuota(ordinaryQuota)}
        </span>
      </div>
    </div>
  )
}

function SummaryMetricCard(props: Omit<SummaryMetric, 'id'>) {
  return (
    <div className='border-border/80 from-card to-muted/35 dark:border-border/70 dark:from-card/90 dark:to-muted/20 flex min-w-0 flex-col justify-start gap-1 rounded-xl border bg-gradient-to-b px-3 py-2.5 shadow-[0_1px_2px_0_rgb(0_0_0/0.03)] dark:shadow-none'>
      <div className='text-muted-foreground flex items-center gap-1.5 text-[11px] font-medium'>
        <span className='shrink-0' aria-hidden='true'>
          {props.icon}
        </span>
        <span className='truncate'>{props.label}</span>
      </div>
      <div className='text-foreground min-w-0 truncate font-mono text-sm leading-tight font-semibold tabular-nums'>
        {props.value}
      </div>
      {props.sublabel && (
        <div
          className={cn(
            'text-muted-foreground min-w-0 text-[11px] leading-tight tabular-nums',
            props.wrapSublabel
              ? 'flex flex-wrap items-center gap-x-1.5 gap-y-0.5'
              : 'truncate'
          )}
        >
          {props.sublabel}
        </div>
      )}
    </div>
  )
}

function BillingBreakdown(props: { log: UsageLog; other: LogOtherData }) {
  const { t } = useTranslation()
  const { log, other } = props
  if (log.type === 7) return null
  const isPerCall = isPerCallBilling(other.model_price)
  const isClaude = other.claude === true
  const isTieredExpr = other.billing_mode === 'tiered_expr'
  const tieredSummary = getTieredBillingSummary(other)
  const pricing = getLogGroupPricing(other)
  const serviceTier = getServiceTierLabel(other)
  const isSubscription = other.billing_source === 'subscription'
  const temporaryQuotaUsed =
    !isSubscription && (other.temporary_quota_used ?? 0) > 0
      ? other.temporary_quota_used!
      : 0

  const rows: Array<{ label: string; value: ReactNode }> = []
  const priceOpts = { digitsLarge: 4, digitsSmall: 6, abbreviate: false }
  const fmtPrice = (usd: number) => formatBillingCurrencyFromUSD(usd, priceOpts)
  const baseInputUSD = other.model_ratio != null ? other.model_ratio * 2.0 : 0

  if (isTieredExpr) {
    rows.push({
      label: t('Billing Mode'),
      value: t('Dynamic Pricing'),
    })
    if (tieredSummary) {
      if (tieredSummary.tier.label) {
        rows.push({
          label: t('Matched Tier'),
          value: tieredSummary.tier.label,
        })
      }
      if (other.tiered_crossed_tier === true) {
        rows.push({
          label: t('Tier changed after completion'),
          value: t('Yes'),
        })
      }
      for (const entry of tieredSummary.priceEntries) {
        rows.push({
          label: t(entry.shortLabel),
          value: `${fmtPrice(entry.price)}/M`,
        })
      }
    } else {
      rows.push({
        label: t('Matched Tier'),
        value: t('No matching results'),
      })
    }
  } else if (isPerCall) {
    rows.push({ label: t('Billing Mode'), value: t('Per-call') })
    if (other.model_price != null) {
      rows.push({
        label: t('Model Price'),
        value: fmtPrice(other.model_price),
      })
    }
  } else {
    rows.push({ label: t('Billing Mode'), value: t('Per-token') })
    if (other.model_ratio != null) {
      rows.push({
        label: t('Input'),
        value: `${fmtPrice(baseInputUSD)}/M`,
      })
    }
    if (other.completion_ratio != null && other.model_ratio != null) {
      rows.push({
        label: t('Output'),
        value: `${fmtPrice(baseInputUSD * other.completion_ratio)}/M`,
      })
    }
  }

  if (serviceTier) {
    rows.push({
      label: t('Service Tier'),
      value: serviceTier,
    })
    rows.push({
      label: t('Service Tier Multiplier'),
      value: `${pricing.serviceTier}x`,
    })
  }

  if (!isTieredExpr && isClaude && hasAnyCacheTokens(other)) {
    if (other.cache_ratio != null && other.cache_ratio !== 1) {
      rows.push({
        label: t('Cache Read'),
        value: `${fmtPrice(baseInputUSD * other.cache_ratio)}/M`,
      })
    }
    if (
      other.cache_creation_ratio != null &&
      other.cache_creation_ratio !== 1
    ) {
      rows.push({
        label: t('Cache Creation'),
        value: `${fmtPrice(baseInputUSD * other.cache_creation_ratio)}/M`,
      })
    }
    if (
      other.cache_creation_ratio_5m != null &&
      other.cache_creation_ratio_5m !== 0
    ) {
      rows.push({
        label: t('Cache Creation (5m)'),
        value: `${fmtPrice(baseInputUSD * other.cache_creation_ratio_5m)}/M`,
      })
    }
    if (
      other.cache_creation_ratio_1h != null &&
      other.cache_creation_ratio_1h !== 0
    ) {
      rows.push({
        label: t('Cache Creation (1h)'),
        value: `${fmtPrice(baseInputUSD * other.cache_creation_ratio_1h)}/M`,
      })
    }
  }

  if (!isTieredExpr) {
    if (other.audio_ratio != null && other.audio_ratio !== 1) {
      rows.push({
        label: t('Audio input'),
        value: `${fmtPrice(baseInputUSD * other.audio_ratio)}/M`,
      })
    }

    if (
      other.audio_completion_ratio != null &&
      other.audio_completion_ratio !== 1
    ) {
      rows.push({
        label: t('Audio output'),
        value: `${fmtPrice(baseInputUSD * other.audio_completion_ratio)}/M`,
      })
    }

    if (other.image_ratio != null && other.image_ratio !== 1) {
      rows.push({
        label: t('Image input'),
        value: `${fmtPrice(baseInputUSD * other.image_ratio)}/M`,
      })
    }
  }

  if (other.web_search && other.web_search_call_count) {
    rows.push({
      label: t('Web Search'),
      value: `${other.web_search_call_count}x${other.web_search_price ? ` (${fmtPrice(other.web_search_price)})` : ''}`,
    })
  }

  if (other.file_search && other.file_search_call_count) {
    rows.push({
      label: t('File Search'),
      value: `${other.file_search_call_count}x${other.file_search_price ? ` (${fmtPrice(other.file_search_price)})` : ''}`,
    })
  }

  if (other.image_generation_call && other.image_generation_call_price) {
    rows.push({
      label: t('Image Generation'),
      value: fmtPrice(other.image_generation_call_price),
    })
  }

  if (other.audio_input_seperate_price && other.audio_input_price) {
    rows.push({
      label: t('Audio Input Price'),
      value: fmtPrice(other.audio_input_price),
    })
  }

  if (other.group_ratio != null || (other.user_group_ratio ?? -1) >= 0) {
    rows.push({
      label: t('usageLogs.originalGroupRatio'),
      value: (
        <span className='inline-flex justify-end'>
          <RatioBadge
            displayRatio={pricing.original}
            timed={other.timed_group_ratio}
          />
        </span>
      ),
    })
    if (pricing.subscription !== 1) {
      rows.push({
        label: t('subscriptionModelRatio.title'),
        value: `${pricing.subscription}x`,
      })
    }
    if (pricing.originalQuota != null) {
      rows.push({
        label: t('usageLogs.originalAmount'),
        value: formatLogQuota(pricing.originalQuota),
      })
    }
    const settlementFormula = `${pricing.original} × ${pricing.subscription} × ${pricing.serviceTier} = ${pricing.settlement}x`
    rows.push({
      label: t('usageLogs.settlementGroupRatio'),
      value: (
        <TooltipProvider delay={200}>
          <Tooltip>
            <TooltipTrigger
              render={
                <span
                  tabIndex={0}
                  className='border-border/80 bg-muted/45 hover:bg-muted/80 decoration-muted-foreground/50 inline-flex cursor-help items-center rounded-md border px-1.5 py-0.5 font-mono text-xs font-semibold tabular-nums underline decoration-dotted underline-offset-2 transition-colors'
                  aria-label={`${pricing.settlement}x (${settlementFormula})`}
                />
              }
            >
              {pricing.settlement}x
            </TooltipTrigger>
            <TooltipContent side='top' className='max-w-xs text-xs'>
              <div className='space-y-1'>
                <div className='font-mono font-semibold tabular-nums'>
                  {settlementFormula}
                </div>
                <div className='text-[11px] opacity-80'>
                  {t('usageLogs.originalGroupRatio')} ×{' '}
                  {t('subscriptionModelRatio.title')} ×{' '}
                  {t('Service Tier Multiplier')}
                </div>
              </div>
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
      ),
    })
  }

  const fee = other.traffic_fee
  if (fee && fee.quota > 0) {
    rows.push(
      { label: t('usageLogs.trafficFree'), value: `${fee.free_mib} MiB` },
      {
        label: t('usageLogs.trafficBillable'),
        value: `${fee.billable_mib} MiB × ${fmtPrice(fee.usd_per_mib)}/MiB`,
      },
      { label: t('usageLogs.trafficFee'), value: formatLogQuota(fee.quota) }
    )
  }

  const settledCostValue =
    log.type === 7 ? (
      '—'
    ) : temporaryQuotaUsed > 0 ? (
      <TooltipProvider delay={200}>
        <Tooltip>
          <TooltipTrigger
            render={
              <span
                tabIndex={0}
                className='decoration-muted-foreground/50 inline-flex cursor-help items-center gap-1 underline decoration-dotted underline-offset-2'
                aria-label={`${formatLogQuota(log.quota)} (${t('usageLogs.temporaryQuotaUsed')}: ${formatLogQuota(temporaryQuotaUsed)})`}
              />
            }
          >
            <Coins
              className='size-3.5 shrink-0 text-teal-600 dark:text-teal-400'
              aria-hidden='true'
            />
            <span>{formatLogQuota(log.quota)}</span>
          </TooltipTrigger>
          <TooltipContent side='top' className='max-w-xs'>
            <QuotaSplitTooltipContent
              totalQuota={log.quota}
              temporaryQuotaUsed={temporaryQuotaUsed}
            />
          </TooltipContent>
        </Tooltip>
      </TooltipProvider>
    ) : (
      formatLogQuota(log.quota)
    )

  return (
    <DetailSection
      icon={<Receipt className='size-3.5' />}
      label={t('Billing Details')}
    >
      <DetailList>
        {rows.map((row, idx) => (
          <DetailRow
            key={idx}
            label={row.label}
            value={row.value}
            align='end'
            mono
          />
        ))}
      </DetailList>
      <DetailRow
        label={t('usageLogs.settledCost')}
        value={settledCostValue}
        emphasize
        mono
      />
    </DetailSection>
  )
}

function TokenBreakdown(props: { log: UsageLog; other: LogOtherData }) {
  const { t } = useTranslation()
  const { log, other } = props

  const rawPromptTokens = log.prompt_tokens || 0
  const promptTokens =
    other.input_tokens_total && other.input_tokens_total > 0
      ? other.input_tokens_total
      : rawPromptTokens
  const completionTokens = log.completion_tokens || 0
  const totalTokens = promptTokens + completionTokens
  const cacheRead = other.cache_tokens || 0
  const cacheWrite = other.cache_creation_tokens || 0
  const cacheWrite5m = other.cache_creation_tokens_5m || 0
  const cacheWrite1h = other.cache_creation_tokens_1h || 0
  const hasTokens = totalTokens > 0

  if (!hasTokens) return null

  const splitCacheWrite = cacheWrite5m + cacheWrite1h
  const effectiveCacheWrite = splitCacheWrite > 0 ? splitCacheWrite : cacheWrite
  const uncachedInput = Math.max(
    promptTokens - cacheRead - effectiveCacheWrite,
    0
  )
  const cacheHitRate =
    promptTokens > 0 && cacheRead > 0 ? (cacheRead / promptTokens) * 100 : null

  const barSegments = [
    { key: 'input', value: uncachedInput, color: 'bg-sky-500/85' },
    { key: 'cache-read', value: cacheRead, color: 'bg-emerald-500/85' },
    {
      key: 'cache-write',
      value: effectiveCacheWrite,
      color: 'bg-violet-500/85',
    },
    { key: 'output', value: completionTokens, color: 'bg-amber-500/85' },
  ].filter((segment) => segment.value > 0)

  const rows: Array<{ label: string; value: string; dotClass?: string }> = []

  rows.push({
    label: t('Input Tokens'),
    value: promptTokens.toLocaleString(),
    dotClass: 'bg-sky-500',
  })
  rows.push({
    label: t('Output Tokens'),
    value: completionTokens.toLocaleString(),
    dotClass: 'bg-amber-500',
  })

  if (cacheRead > 0) {
    rows.push({
      label: t('Cache Read'),
      value: cacheRead.toLocaleString(),
      dotClass: 'bg-emerald-500',
    })
  }

  if (cacheWrite > 0 && cacheWrite5m === 0 && cacheWrite1h === 0) {
    rows.push({
      label: t('Cache Write'),
      value: cacheWrite.toLocaleString(),
      dotClass: 'bg-violet-500',
    })
  }

  if (cacheWrite5m > 0) {
    rows.push({
      label: t('Cache Write (5m)'),
      value: cacheWrite5m.toLocaleString(),
      dotClass: 'bg-violet-500',
    })
  }

  if (cacheWrite1h > 0) {
    rows.push({
      label: t('Cache Write (1h)'),
      value: cacheWrite1h.toLocaleString(),
      dotClass: 'bg-violet-400',
    })
  }

  if (other.image && other.image_output) {
    rows.push({
      label: t('Image Tokens'),
      value: other.image_output.toLocaleString(),
      dotClass: 'bg-pink-500',
    })
  }

  return (
    <DetailSection
      icon={<Layers className='size-3.5' />}
      label={t('Token Breakdown')}
      action={
        cacheHitRate !== null ? (
          <StatusBadge
            label={`${t('usageLogs.cacheHitRate')} ${cacheHitRate.toFixed(1)}%`}
            variant={cacheHitRate >= 80 ? 'success' : 'warning'}
            size='sm'
            copyable={false}
            className='font-mono tabular-nums'
          />
        ) : undefined
      }
    >
      {barSegments.length > 0 && (
        <div
          className='bg-muted/70 mb-2.5 flex h-1.5 w-full overflow-hidden rounded-full'
          aria-hidden='true'
        >
          {barSegments.map((segment) => (
            <div
              key={segment.key}
              className={cn('h-full transition-all', segment.color)}
              style={{ width: `${(segment.value / totalTokens) * 100}%` }}
            />
          ))}
        </div>
      )}
      <DetailList>
        {rows.map((row, idx) => (
          <DetailRow
            key={idx}
            label={
              <span className='inline-flex items-center gap-1.5'>
                {row.dotClass && (
                  <span
                    className={cn(
                      'size-1.5 shrink-0 rounded-full',
                      row.dotClass
                    )}
                    aria-hidden='true'
                  />
                )}
                <span>{row.label}</span>
              </span>
            }
            value={row.value}
            align='end'
            mono
          />
        ))}
      </DetailList>
      <DetailRow
        label={t('Total Tokens')}
        value={totalTokens.toLocaleString()}
        emphasize
        mono
      />
    </DetailSection>
  )
}

interface DetailsDialogProps {
  log: UsageLog
  isAdmin: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function DetailsDialog(props: DetailsDialogProps) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const { sensitiveVisible } = useUsageLogsContext()
  const upstreamAccount = props.isAdmin ? props.log.upstream_account : undefined
  const details = props.log.content ?? ''
  const other = parseLogOther(props.log.other)
  const typeConfig = getLogTypeConfig(props.log.type, props.log.status)
  const clientInfo = status?.request_clients?.find(
    (item) => item.id === other?.request_client
  )

  const isViolation = isViolationFeeLog(other)
  const isRefund = props.log.type === 6
  const isConsume = props.log.type === 2
  const isError = props.log.type === 5
  const hasRelayDiagnostics =
    isError ||
    props.log.type === LOG_TYPE_ENUM.INTERRUPTED ||
    props.log.type === LOG_TYPE_ENUM.RATE_LIMITED
  const isTopup = props.log.type === 1
  const isManage = props.log.type === 3
  const isSubscription = other?.billing_source === 'subscription'
  const isTieredBilling =
    isConsume &&
    !isViolation &&
    other?.billing_mode === 'tiered_expr' &&
    !!other?.expr_b64
  const hasAudioTokens = other?.ws || other?.audio
  const showTiming = isTimingLogType(props.log.type)
  const showAdminIp =
    !!props.log.ip && (showTiming || (props.isAdmin && isTopup))
  const adminInfo = other?.admin_info
  const topupAuditFields =
    isTopup && props.isAdmin && adminInfo
      ? ([
          adminInfo.payment_method && {
            label: t('Order Payment Method'),
            value: adminInfo.payment_method,
          },
          adminInfo.callback_payment_method && {
            label: t('Callback Payment Method'),
            value: adminInfo.callback_payment_method,
          },
          adminInfo.caller_ip && {
            label: t('Callback Caller IP'),
            value: adminInfo.caller_ip,
          },
          adminInfo.server_ip && {
            label: t('Server IP'),
            value: adminInfo.server_ip,
          },
          adminInfo.node_name && {
            label: t('Node Name'),
            value: adminInfo.node_name,
          },
          adminInfo.version && {
            label: t('System Version'),
            value: adminInfo.version,
          },
        ].filter(Boolean) as Array<{ label: string; value: string }>)
      : []
  const showLegacyTopupWarning = isTopup && props.isAdmin && !adminInfo
  const showTopupAuditSection =
    isTopup &&
    props.isAdmin &&
    (topupAuditFields.length > 0 || showLegacyTopupWarning)
  const manageOperator = (() => {
    if (!isManage || !props.isAdmin || !adminInfo) return null
    const username = adminInfo.admin_username
    const id = adminInfo.admin_id
    const hasUsername = username != null && String(username).trim() !== ''
    const hasId = id != null && String(id).trim() !== ''
    if (!hasUsername && !hasId) return null
    if (hasUsername && hasId) return `${username} (ID: ${id})`
    if (hasUsername) return String(username)
    return `ID: ${id}`
  })()

  const requestPath = other?.request_path
  const conversionChain =
    other && Array.isArray(other.request_conversion)
      ? other.request_conversion.filter(Boolean)
      : []
  const showConversion =
    props.isAdmin &&
    props.log.type !== 6 &&
    (requestPath || conversionChain.length > 0)

  const channelAffinity = other?.admin_info?.channel_affinity
  const sessionKeyInfo = getUsageLogSessionKeyInfo(
    other?.admin_info?.session_key,
    channelAffinity
  )
  const sessionKey = getChannelAffinitySessionKey(sessionKeyInfo)
  const sessionKeyDisplay = formatChannelAffinitySessionKey(sessionKey)
  const resolvedGroup = props.log.group || other?.group || ''
  const temporaryQuotaUsed =
    isConsume && !isSubscription && (other?.temporary_quota_used ?? 0) > 0
      ? other!.temporary_quota_used!
      : 0

  const promptTokens =
    other?.input_tokens_total && other.input_tokens_total > 0
      ? other.input_tokens_total
      : props.log.prompt_tokens || 0
  const completionTokens = props.log.completion_tokens || 0
  const totalTokens = promptTokens + completionTokens
  const hasTokenBreakdown =
    isDisplayableType(props.log.type) && Boolean(other) && totalTokens > 0
  const hasBillingBreakdown =
    isConsume && Boolean(other) && !isViolation && props.log.type !== 7

  const summaryMetrics: SummaryMetric[] = []
  if (isConsume || isViolation || isTopup || isRefund || props.log.type === 7) {
    const rawQuotaValue = isViolation
      ? (other?.fee_quota ?? props.log.quota)
      : props.log.quota
    const costValue = isSubscription ? (
      <StatusBadge
        label={t('Subscription')}
        variant='success'
        size='sm'
        copyable={false}
      />
    ) : props.log.type === 7 ? (
      <span className='text-muted-foreground'>—</span>
    ) : temporaryQuotaUsed > 0 ? (
      <TooltipProvider delay={200}>
        <Tooltip>
          <TooltipTrigger
            render={
              <span
                tabIndex={0}
                className='inline-flex cursor-help items-center gap-1.5'
                aria-label={`${formatLogQuota(rawQuotaValue)} (${t('usageLogs.temporaryQuotaUsed')}: ${formatLogQuota(temporaryQuotaUsed)})`}
              />
            }
          >
            <span>{formatLogQuota(rawQuotaValue)}</span>
            <span className='inline-flex size-4 shrink-0 items-center justify-center rounded-full bg-teal-500/15 text-teal-600 dark:bg-teal-400/20 dark:text-teal-300'>
              <Coins className='size-2.5' aria-hidden='true' />
            </span>
          </TooltipTrigger>
          <TooltipContent side='top' className='max-w-xs'>
            <QuotaSplitTooltipContent
              totalQuota={rawQuotaValue}
              temporaryQuotaUsed={temporaryQuotaUsed}
            />
          </TooltipContent>
        </Tooltip>
      </TooltipProvider>
    ) : (
      formatLogQuota(rawQuotaValue)
    )
    const costSublabel =
      isSubscription && other?.subscription_consumed != null
        ? formatLogQuota(other.subscription_consumed)
        : isConsume && !isViolation && other?.billing_mode === 'tiered_expr'
          ? other.matched_tier
            ? `${t('Dynamic Pricing')} · ${other.matched_tier}`
            : t('Dynamic Pricing')
          : undefined

    summaryMetrics.push({
      id: 'cost',
      label: t('Cost'),
      icon: <Coins className='size-3' />,
      value: costValue,
      sublabel: costSublabel,
    })
  }

  if (hasTokenBreakdown) {
    summaryMetrics.push({
      id: 'tokens',
      label: t('Tokens'),
      icon: <Layers className='size-3' />,
      value: totalTokens.toLocaleString(),
      sublabel: (
        <>
          <span className='whitespace-nowrap'>
            {t('Input')} {promptTokens.toLocaleString()}
          </span>
          <span aria-hidden='true'>·</span>
          <span className='whitespace-nowrap'>
            {t('Output')} {completionTokens.toLocaleString()}
          </span>
        </>
      ),
      wrapSublabel: true,
    })
  }

  if (props.log.type === 7) {
    summaryMetrics.push({
      id: 'timing',
      label: t('Response Time'),
      icon: <Clock className='size-3' />,
      value: <PendingLogTiming startedAt={props.log.created_at} />,
    })
  } else if (showTiming && props.log.use_time > 0) {
    const frtSeconds =
      props.log.is_stream && other?.frt != null && other.frt > 0
        ? other.frt / 1000
        : null
    summaryMetrics.push({
      id: 'timing',
      label: t('Response Time'),
      icon: <Clock className='size-3' />,
      value: (
        <span
          className={timingTextColorClass(
            getResponseTimeColor(
              props.log.use_time,
              props.log.completion_tokens
            )
          )}
        >
          {formatUseTime(props.log.use_time)}
        </span>
      ),
      sublabel:
        frtSeconds !== null ? (
          <span
            className={timingTextColorClass(
              getFirstResponseTimeColor(frtSeconds)
            )}
          >
            FRT {formatUseTime(frtSeconds)}
          </span>
        ) : undefined,
    })
  }

  if (resolvedGroup) {
    const groupSublabel =
      props.isAdmin && props.log.channel > 0
        ? `#${props.log.channel}${props.log.channel_name ? ` · ${props.log.channel_name}` : ''}`
        : props.log.token_name || undefined
    summaryMetrics.push({
      id: 'group',
      label: t('Group'),
      icon: <Hash className='size-3' />,
      value: resolvedGroup,
      sublabel: groupSublabel,
    })
  } else if (props.isAdmin && props.log.channel > 0) {
    summaryMetrics.push({
      id: 'channel',
      label: t('Channel'),
      icon: <Server className='size-3' />,
      value: `#${props.log.channel}`,
      sublabel: props.log.channel_name || undefined,
    })
  }

  const showNonConsumeBillingSource =
    props.isAdmin && !isConsume && props.log.type !== 6 && Boolean(adminInfo)
  const hasBasicInfo = Boolean(
    props.log.request_id ||
    props.log.upstream_request_id ||
    upstreamAccount ||
    (props.isAdmin && props.log.channel > 0) ||
    (props.isAdmin && sessionKeyDisplay) ||
    (props.isAdmin && sessionKeyInfo?.rule_name) ||
    (props.isAdmin &&
      (channelAffinity?.key_source ||
        channelAffinity?.key_path ||
        channelAffinity?.key_key)) ||
    props.log.token_name ||
    resolvedGroup ||
    other?.request_host ||
    other?.user_agent ||
    showAdminIp ||
    manageOperator ||
    other?.is_system_prompt_overwritten ||
    showNonConsumeBillingSource
  )

  const compaction = getLogCompactionLabel(other, t)
  const requestModeLabel = showTiming
    ? getLogRequestModeLabel(props.log.is_stream, other, t)
    : ''
  const logUserDisplay =
    props.isAdmin && (props.log.display_name || props.log.username)
      ? getLogUserName(props.log)
      : ''
  const hasFourWithTokens =
    summaryMetrics.length >= 4 && summaryMetrics[1]?.id === 'tokens'

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent
        className={cn(
          'min-w-0 gap-0 overflow-hidden p-0',
          'max-sm:max-h-[calc(100dvh-1.5rem)] max-sm:w-[calc(100vw-1.5rem)] max-sm:max-w-[calc(100vw-1.5rem)]',
          isTieredBilling ? 'sm:max-w-4xl lg:max-w-5xl' : 'sm:max-w-3xl'
        )}
      >
        <DialogHeader className='border-border/70 bg-muted/25 dark:bg-muted/15 border-b px-5 pt-4 pr-11 pb-3.5 max-sm:px-4 max-sm:pt-3.5 max-sm:pr-10 max-sm:pb-3'>
          <div className='flex min-w-0 flex-wrap items-center gap-2'>
            <DialogTitle className='text-base font-semibold tracking-tight'>
              {t('Log Details')}
            </DialogTitle>
            <StatusBadge
              label={t(typeConfig.label)}
              variant={typeConfig.color as StatusBadgeProps['variant']}
              size='sm'
              copyable={false}
            />
            {compaction && (
              <StatusBadge label={compaction} variant='info' copyable={false} />
            )}
            {requestModeLabel && (
              <Badge
                variant='outline'
                className='border-border/80 bg-background/80 text-muted-foreground h-5 rounded-md px-1.5 text-[11px] font-medium'
              >
                {requestModeLabel}
              </Badge>
            )}
          </div>
          <DialogDescription className='sr-only'>
            {t('View the complete details for this log entry')}
          </DialogDescription>
          {(props.log.model_name ||
            other?.reasoning_effort ||
            props.log.created_at > 0 ||
            logUserDisplay) && (
            <div className='flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1.5 pt-0.5'>
              {props.log.model_name && (
                <ModelBadge
                  modelName={props.log.model_name}
                  className='bg-background/90 border-border/80 dark:bg-muted/40'
                />
              )}
              {other?.reasoning_effort && (
                <span className='inline-flex items-center gap-1'>
                  <ReasoningEffortBadge effort={other.reasoning_effort} />
                  {other.reasoning_effort_auto && <ReasoningEffortAutoIcon />}
                </span>
              )}
              {props.log.created_at > 0 && (
                <span className='text-muted-foreground inline-flex items-center gap-1 font-mono text-xs tabular-nums'>
                  <Clock className='size-3 shrink-0' aria-hidden='true' />
                  {formatTimestampToDate(props.log.created_at)}
                </span>
              )}
              {logUserDisplay && (
                <span className='text-muted-foreground truncate text-xs'>
                  · {logUserDisplay}
                </span>
              )}
            </div>
          )}
        </DialogHeader>

        <ScrollArea className='max-h-[74vh] min-w-0 overflow-hidden max-sm:max-h-[calc(100dvh-7.5rem)]'>
          <div className='w-full max-w-full min-w-0 space-y-3.5 px-5 py-4 max-sm:space-y-3 max-sm:px-4 max-sm:py-3.5'>
            {/* Hero KPI Summary Strip */}
            {summaryMetrics.length > 0 && (
              <div
                className={cn(
                  'grid min-w-0 gap-2.5',
                  summaryMetrics.length === 1 && 'grid-cols-1',
                  summaryMetrics.length === 2 && 'grid-cols-2',
                  summaryMetrics.length === 3 &&
                    (summaryMetrics.some((m) => m.id === 'tokens')
                      ? 'grid-cols-1 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_minmax(0,1fr)]'
                      : 'grid-cols-1 sm:grid-cols-3'),
                  summaryMetrics.length >= 4 &&
                    (hasFourWithTokens
                      ? 'grid-cols-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.45fr)_minmax(0,1fr)_minmax(0,1fr)]'
                      : 'grid-cols-2 sm:grid-cols-4')
                )}
              >
                {summaryMetrics.map(({ id, ...metric }) => (
                  <SummaryMetricCard key={id} {...metric} />
                ))}
              </div>
            )}

            {/* High-priority diagnostic sections */}
            {props.isAdmin && other?.reject_reason && (
              <DetailSection
                icon={<AlertTriangle className='size-3.5' />}
                label={t('Reject Reason')}
                variant='danger'
              >
                <p className='text-foreground text-xs leading-relaxed break-words'>
                  {other.reject_reason}
                </p>
              </DetailSection>
            )}

            {isViolation && other && (
              <DetailSection
                icon={<AlertTriangle className='size-3.5' />}
                label={t('Violation Fee')}
                variant='danger'
              >
                <DetailList>
                  {other.violation_fee_code && (
                    <DetailRow
                      label={t('Violation Code')}
                      value={other.violation_fee_code}
                      copyValue={other.violation_fee_code}
                      mono
                    />
                  )}
                  {other.violation_fee_marker && (
                    <DetailRow
                      label={t('Violation Marker')}
                      value={other.violation_fee_marker}
                    />
                  )}
                  <DetailRow
                    label={t('Fee Amount')}
                    value={formatLogQuota(other.fee_quota ?? props.log.quota)}
                    mono
                  />
                </DetailList>
              </DetailSection>
            )}

            {hasRelayDiagnostics &&
              (other?.status_code ||
                other?.error_code ||
                other?.error_type ||
                adminInfo?.upstream_error_body) && (
                <DetailSection
                  icon={<AlertTriangle className='size-3.5' />}
                  label={t('Upstream Response')}
                  variant={isError ? 'danger' : 'default'}
                  action={
                    adminInfo?.upstream_error_body ? (
                      <CopyButton
                        value={adminInfo.upstream_error_body}
                        size='icon'
                        variant='ghost'
                        aria-label={t('Copy to clipboard')}
                        className='text-muted-foreground hover:text-foreground size-6 rounded-md'
                        iconClassName='size-3'
                      />
                    ) : undefined
                  }
                >
                  <DetailList>
                    {other?.status_code != null && (
                      <DetailRow
                        label={t('Status Code')}
                        value={
                          <Badge
                            variant={isError ? 'destructive' : 'secondary'}
                            className='rounded-md font-mono tabular-nums'
                          >
                            {String(other.status_code)}
                          </Badge>
                        }
                      />
                    )}
                    {other?.error_code && (
                      <DetailRow
                        label={t('Code')}
                        value={other.error_code}
                        copyValue={other.error_code}
                        mono
                      />
                    )}
                    {other?.error_type && (
                      <DetailRow
                        label={t('Type')}
                        value={other.error_type}
                        mono
                      />
                    )}
                  </DetailList>
                  {adminInfo?.upstream_error_body && (
                    <pre className='border-border/70 bg-muted/40 text-foreground dark:bg-background/60 mt-2 max-h-44 overflow-y-auto rounded-lg border p-2.5 font-mono text-[11px] leading-relaxed break-words whitespace-pre-wrap'>
                      {adminInfo.upstream_error_body}
                    </pre>
                  )}
                </DetailSection>
              )}

            {props.isAdmin &&
              other?.stream_status &&
              other.stream_status.status !== 'ok' && (
                <DetailSection
                  icon={<Waves className='size-3.5' />}
                  label={t('Stream Status')}
                  variant='warning'
                >
                  <DetailList>
                    <DetailRow
                      label={t('Status')}
                      value={
                        <StatusBadge
                          label={t(typeConfig.label)}
                          variant={
                            typeConfig.color as StatusBadgeProps['variant']
                          }
                          size='sm'
                          copyable={false}
                        />
                      }
                    />
                    {other.stream_status.end_reason && (
                      <DetailRow
                        label={t('End Reason')}
                        value={other.stream_status.end_reason}
                      />
                    )}
                    {(other.stream_status.error_count ?? 0) > 0 && (
                      <DetailRow
                        label={t('Soft Errors')}
                        value={String(other.stream_status.error_count)}
                        mono
                      />
                    )}
                    {other.stream_status.end_error && (
                      <DetailRow
                        label={t('End Error')}
                        value={other.stream_status.end_error}
                      />
                    )}
                  </DetailList>
                  {Array.isArray(other.stream_status.errors) &&
                    other.stream_status.errors.length > 0 && (
                      <pre className='border-border/70 bg-muted/40 text-foreground dark:bg-background/60 mt-2 max-h-36 overflow-y-auto rounded-lg border p-2.5 font-mono text-[11px] leading-relaxed break-words whitespace-pre-wrap'>
                        {other.stream_status.errors.join('\n')}
                      </pre>
                    )}
                </DetailSection>
              )}

            {props.isAdmin &&
              Boolean(other?.admin_info?.retry_errors?.length) && (
                <DetailSection
                  icon={<RefreshCw className='size-3.5' />}
                  label={t('usageLogs.retryHistory')}
                  badge={
                    <Badge
                      variant='secondary'
                      className='h-4 rounded-md px-1.5 font-mono text-[10px] tabular-nums'
                    >
                      {other?.admin_info?.retry_errors?.length}
                    </Badge>
                  }
                >
                  <div className='space-y-1.5'>
                    {other?.admin_info?.retry_errors?.map((attempt, index) => (
                      <div
                        key={index}
                        className='border-border/70 bg-muted/35 dark:bg-muted/20 flex min-w-0 flex-wrap items-baseline gap-1.5 rounded-lg border px-2.5 py-2 text-xs'
                      >
                        <Badge
                          variant='outline'
                          className='bg-background/80 h-5 rounded-md px-1.5 font-mono text-[11px] tabular-nums'
                        >
                          #{attempt.channel}
                        </Badge>
                        {attempt.status && (
                          <StatusBadge
                            label={t(
                              getLogTypeConfig(
                                LOG_TYPE_ENUM.ERROR,
                                attempt.status
                              ).label
                            )}
                            variant={
                              getLogTypeConfig(
                                LOG_TYPE_ENUM.ERROR,
                                attempt.status
                              ).color as StatusBadgeProps['variant']
                            }
                            size='sm'
                            copyable={false}
                          />
                        )}
                        <span className='text-foreground/90 min-w-0 flex-1 leading-relaxed break-all sm:break-words'>
                          {attempt.message}
                        </span>
                      </div>
                    ))}
                  </div>
                </DetailSection>
              )}

            {/* Overview / Basic Info Card */}
            {hasBasicInfo && (
              <DetailSection
                icon={<Info className='size-3.5' />}
                label={t('Basic Info')}
              >
                <DetailList>
                  {props.log.request_id && (
                    <DetailRow
                      label={t('Request ID')}
                      value={props.log.request_id}
                      copyValue={props.log.request_id}
                      mono
                    />
                  )}
                  {props.log.upstream_request_id && (
                    <DetailRow
                      label={t('Upstream Request ID')}
                      value={props.log.upstream_request_id}
                      copyValue={props.log.upstream_request_id}
                      mono
                    />
                  )}
                  {props.isAdmin && props.log.channel > 0 && (
                    <DetailRow
                      label={t('Channel')}
                      copyValue={
                        props.log.channel_name
                          ? `${props.log.channel} (${props.log.channel_name})`
                          : String(props.log.channel)
                      }
                      value={
                        <span className='inline-flex flex-wrap items-center gap-1.5'>
                          <span className='font-mono font-medium'>
                            #{props.log.channel}
                          </span>
                          {props.log.channel_name && (
                            <span className='text-muted-foreground font-sans'>
                              ({props.log.channel_name})
                            </span>
                          )}
                        </span>
                      }
                    />
                  )}
                  {upstreamAccount && (
                    <DetailRow
                      label={t('usageLogs.upstreamAccount')}
                      copyValue={
                        sensitiveVisible
                          ? String(upstreamAccount.account_id)
                          : undefined
                      }
                      value={
                        sensitiveVisible ? (
                          <span className='inline-flex flex-wrap items-baseline gap-x-2'>
                            {upstreamAccount.name && (
                              <span className='font-medium break-all'>
                                {upstreamAccount.name}
                              </span>
                            )}
                            <span className='text-muted-foreground tabular-nums'>
                              {t('upstreamUsage.remoteId')} #
                              {upstreamAccount.account_id}
                            </span>
                            {upstreamAccount.id && (
                              <span className='text-muted-foreground tabular-nums'>
                                {t('upstreamUsage.localId')} #
                                {upstreamAccount.id}
                              </span>
                            )}
                          </span>
                        ) : (
                          '••••'
                        )
                      }
                    />
                  )}
                  {props.isAdmin && sessionKeyDisplay && (
                    <DetailRow
                      label={t('Session Key')}
                      copyValue={sessionKey}
                      value={
                        <span className='flex min-w-0 flex-wrap items-center gap-1.5'>
                          <StatusBadge
                            label={sessionKeyDisplay}
                            variant='amber'
                            size='sm'
                            copyText={sessionKey}
                            className='rounded-md font-mono'
                          />
                          {sessionKeyInfo?.key_fp && (
                            <span className='text-muted-foreground font-mono text-[11px]'>
                              {t('Key Fingerprint')}: {sessionKeyInfo.key_fp}
                            </span>
                          )}
                        </span>
                      }
                    />
                  )}
                  {props.isAdmin && sessionKeyInfo?.rule_name && (
                    <DetailRow
                      label={t('Session Key Rule')}
                      value={sessionKeyInfo.rule_name}
                      copyValue={sessionKeyInfo.rule_name}
                      mono
                    />
                  )}
                  {props.isAdmin &&
                    (channelAffinity?.key_source ||
                      channelAffinity?.key_path ||
                      channelAffinity?.key_key) &&
                    (() => {
                      const affinitySource = [
                        channelAffinity.key_source,
                        channelAffinity.key_path || channelAffinity.key_key,
                      ]
                        .filter(Boolean)
                        .join(':')
                      return (
                        <DetailRow
                          label={t('Affinity Source')}
                          value={affinitySource}
                          copyValue={affinitySource}
                          mono
                        />
                      )
                    })()}
                  {props.log.token_name && (
                    <DetailRow
                      label={t('Token')}
                      value={props.log.token_name}
                      copyValue={props.log.token_name}
                      mono
                    />
                  )}
                  {resolvedGroup && (
                    <DetailRow
                      label={t('Group')}
                      value={resolvedGroup}
                      copyValue={resolvedGroup}
                      mono
                    />
                  )}
                  {other?.request_host && (
                    <DetailRow
                      label={t('API Source Domain')}
                      value={other.request_host}
                      copyValue={other.request_host}
                      mono
                    />
                  )}
                  {other?.user_agent && (
                    <DetailRow
                      label='User-Agent'
                      value={
                        <span className='inline-flex min-w-0 items-center gap-1.5'>
                          <RequestClientIcon client={clientInfo} />
                          <span className='min-w-0 break-all sm:break-words'>
                            {other.user_agent}
                          </span>
                        </span>
                      }
                      copyValue={other.user_agent}
                      mono
                    />
                  )}
                  {showAdminIp && (
                    <DetailRow
                      label={t('IP Address')}
                      value={
                        <span className='inline-flex items-center gap-1.5'>
                          <Globe
                            className='text-warning size-3 shrink-0'
                            aria-hidden='true'
                          />
                          <span>{props.log.ip}</span>
                        </span>
                      }
                      copyValue={props.log.ip}
                      mono
                    />
                  )}
                  {manageOperator && (
                    <DetailRow
                      label={
                        <span className='inline-flex items-center gap-1.5'>
                          <UserCog
                            className='text-muted-foreground size-3.5'
                            aria-hidden='true'
                          />
                          {t('Operator Admin')}
                        </span>
                      }
                      value={manageOperator}
                      copyValue={manageOperator}
                      copyLabel={`${t('Copy')}: ${t('Operator Admin')}`}
                      mono
                    />
                  )}
                  {other?.is_system_prompt_overwritten && (
                    <DetailRow
                      label={t('System Prompt')}
                      copyValue={t('Overwritten')}
                      value={
                        <StatusBadge
                          label={t('Overwritten')}
                          variant='orange'
                          size='sm'
                          copyable={false}
                        />
                      }
                    />
                  )}
                  {showNonConsumeBillingSource && adminInfo && (
                    <DetailRow
                      label={t('Billing Source')}
                      copyValue={
                        adminInfo.local_count_tokens
                          ? t('Local Billing')
                          : t('Upstream Response')
                      }
                      value={
                        <span className='inline-flex items-center gap-1.5'>
                          {adminInfo.local_count_tokens ? (
                            <Monitor
                              className='text-info size-3'
                              aria-hidden='true'
                            />
                          ) : (
                            <Cloud
                              className='text-success size-3'
                              aria-hidden='true'
                            />
                          )}
                          <span>
                            {adminInfo.local_count_tokens
                              ? t('Local Billing')
                              : t('Upstream Response')}
                          </span>
                        </span>
                      }
                    />
                  )}
                </DetailList>
              </DetailSection>
            )}

            {/* Model mapping */}
            {other?.is_model_mapped && other?.upstream_model_name && (
              <DetailSection
                icon={<Sparkles className='size-3.5' />}
                label={t('Model Mapping')}
              >
                <div className='flex min-w-0 flex-wrap items-center gap-2 text-xs'>
                  <div className='border-border/70 bg-muted/40 dark:bg-muted/25 flex min-w-0 flex-col gap-0.5 rounded-lg border px-2.5 py-1.5'>
                    <span className='text-muted-foreground text-[10px] font-medium'>
                      {t('Request Model')}
                    </span>
                    <span className='text-foreground font-mono font-medium break-all'>
                      {props.log.model_name}
                    </span>
                  </div>
                  <ArrowRight
                    className='text-muted-foreground size-3.5 shrink-0'
                    aria-hidden='true'
                  />
                  <div className='border-primary/25 bg-primary/[0.04] dark:border-primary/30 dark:bg-primary/10 flex min-w-0 flex-col gap-0.5 rounded-lg border px-2.5 py-1.5'>
                    <span className='text-muted-foreground text-[10px] font-medium'>
                      {t('Actual Model')}
                    </span>
                    <span className='text-foreground font-mono font-medium break-all'>
                      {other.upstream_model_name}
                    </span>
                  </div>
                </div>
              </DetailSection>
            )}

            {/* Token & Billing Breakdown */}
            {(hasTokenBreakdown || hasBillingBreakdown) && (
              <div
                className={cn(
                  'grid min-w-0 grid-cols-1 gap-3.5',
                  hasTokenBreakdown &&
                    hasBillingBreakdown &&
                    'md:grid-cols-2 md:items-start'
                )}
              >
                {hasTokenBreakdown && other && (
                  <TokenBreakdown log={props.log} other={other} />
                )}
                {hasBillingBreakdown && other && (
                  <BillingBreakdown log={props.log} other={other} />
                )}
              </div>
            )}

            {/* Tiered pricing breakdown (when billing_mode is tiered_expr) */}
            {isTieredBilling && other?.expr_b64 && (
              <DetailSection
                icon={<Tag className='size-3.5' />}
                label={t('Dynamic Pricing')}
                badge={
                  other.matched_tier ? (
                    <StatusBadge
                      label={other.matched_tier}
                      variant='success'
                      size='sm'
                      copyable={false}
                      className='rounded-md'
                    />
                  ) : undefined
                }
                action={
                  other.tiered_crossed_tier ? (
                    <StatusBadge
                      label={t('Tier changed after completion')}
                      variant='warning'
                      size='sm'
                      copyable={false}
                      className='rounded-md'
                    />
                  ) : undefined
                }
              >
                <DynamicPricingBreakdown
                  billingExpr={decodeBillingExprB64(other.expr_b64)}
                  matchedTierLabel={other.matched_tier}
                  hideCacheColumns={!hasAnyCacheTokens(other)}
                  variant='compact'
                />
              </DetailSection>
            )}

            {/* Audio/WebSocket token breakdown */}
            {hasAudioTokens && other && (
              <DetailSection
                icon={<Headphones className='size-3.5' />}
                label={t('Audio Tokens')}
              >
                <DetailList>
                  {other.audio_input != null && other.audio_input > 0 && (
                    <DetailRow
                      label={t('Audio Input')}
                      value={formatTokens(other.audio_input)}
                      align='end'
                      mono
                    />
                  )}
                  {other.audio_output != null && other.audio_output > 0 && (
                    <DetailRow
                      label={t('Audio Output')}
                      value={formatTokens(other.audio_output)}
                      align='end'
                      mono
                    />
                  )}
                  {other.text_input != null && other.text_input > 0 && (
                    <DetailRow
                      label={t('Text Input')}
                      value={formatTokens(other.text_input)}
                      align='end'
                      mono
                    />
                  )}
                  {other.text_output != null && other.text_output > 0 && (
                    <DetailRow
                      label={t('Text Output')}
                      value={formatTokens(other.text_output)}
                      align='end'
                      mono
                    />
                  )}
                </DetailList>
              </DetailSection>
            )}

            {/* Subscription billing details */}
            {isSubscription && other && (
              <DetailSection
                icon={<CreditCard className='size-3.5' />}
                label={t('Subscription Billing')}
              >
                <DetailList>
                  {other.subscription_plan_id && (
                    <DetailRow
                      label={t('Plan')}
                      value={`#${other.subscription_plan_id} ${other.subscription_plan_title || ''}`.trim()}
                      align='end'
                    />
                  )}
                  {other.subscription_id && (
                    <DetailRow
                      label={t('Instance')}
                      value={`#${other.subscription_id}`}
                      align='end'
                      mono
                    />
                  )}
                  {other.subscription_pre_consumed != null && (
                    <DetailRow
                      label={t('Pre-consumed')}
                      value={formatLogQuota(other.subscription_pre_consumed)}
                      align='end'
                      mono
                    />
                  )}
                  {other.subscription_post_delta != null &&
                    other.subscription_post_delta !== 0 && (
                      <DetailRow
                        label={t('Post Delta')}
                        value={formatLogQuota(other.subscription_post_delta)}
                        align='end'
                        mono
                      />
                    )}
                  {other.subscription_consumed != null && (
                    <DetailRow
                      label={t('Final Consumed')}
                      value={formatLogQuota(other.subscription_consumed)}
                      align='end'
                      mono
                    />
                  )}
                  {other.subscription_remain != null && (
                    <DetailRow
                      label={t('Remaining')}
                      value={`${formatLogQuota(other.subscription_remain)}${other.subscription_total != null ? ` / ${formatLogQuota(other.subscription_total)}` : ''}`}
                      align='end'
                      mono
                    />
                  )}
                </DetailList>
              </DetailSection>
            )}

            {/* Refund details (type=6) */}
            {isRefund && other && (other.task_id || other.reason) && (
              <DetailSection
                icon={<RotateCcw className='size-3.5' />}
                label={t('Refund Details')}
              >
                <DetailList>
                  {other.task_id && (
                    <DetailRow
                      label={t('Task ID')}
                      value={other.task_id}
                      copyValue={other.task_id}
                      mono
                    />
                  )}
                  {other.reason && (
                    <DetailRow label={t('Reason')} value={other.reason} />
                  )}
                </DetailList>
              </DetailSection>
            )}

            {/* Top-up audit info (type=1, admin only) */}
            {showTopupAuditSection && (
              <DetailSection
                icon={<ShieldCheck className='size-3.5' />}
                label={t('Top-up Audit Info')}
              >
                {topupAuditFields.length > 0 && (
                  <DetailList>
                    {topupAuditFields.map((field, idx) => (
                      <DetailRow
                        key={idx}
                        label={field.label}
                        value={field.value}
                        copyValue={field.value}
                        mono
                      />
                    ))}
                  </DetailList>
                )}
                {showLegacyTopupWarning && (
                  <div className='border-warning/30 bg-warning/10 text-warning mt-1 flex items-start gap-2 rounded-lg border px-2.5 py-2 text-xs'>
                    <Info
                      className='mt-0.5 size-3.5 shrink-0'
                      aria-hidden='true'
                    />
                    <span className='leading-relaxed'>
                      {t(
                        'This record was written by a pre-upgrade instance and lacks audit info. Upgrade the instance to record server IP, callback IP, payment method and system version.'
                      )}
                    </span>
                  </div>
                )}
              </DetailSection>
            )}

            {/* Route, Timing & Request Body */}
            <RouteSection
              other={other}
              model={props.log.model_name}
              group={resolvedGroup || undefined}
              billed={isConsume && !isViolation}
              isAdmin={props.isAdmin}
            />
            <RelayTimingSection other={other} />
            {(showTiming ||
              other?.client_request_body ||
              other?.upstream_request_body) && (
              <RequestBodySection other={other} />
            )}

            {/* Request conversion (admin only, not for refund) */}
            {showConversion && (
              <DetailSection
                icon={<Route className='size-3.5' />}
                label={t('Request Conversion')}
              >
                <DetailList>
                  {requestPath && (
                    <DetailRow
                      label={t('Path')}
                      value={requestPath}
                      copyValue={requestPath}
                      copyLabel={`${t('Copy')}: ${t('Path')}`}
                      mono
                    />
                  )}
                  <DetailRow
                    label={t('Request Conversion')}
                    value={
                      conversionChain.length <= 1 ? (
                        <Badge
                          variant='secondary'
                          className='rounded-md font-medium'
                        >
                          {t('Native format')}
                        </Badge>
                      ) : (
                        <span className='inline-flex flex-wrap items-center gap-1'>
                          {conversionChain.map((step, index) => (
                            <span
                              key={`${step}-${index}`}
                              className='inline-flex items-center gap-1'
                            >
                              {index > 0 && (
                                <ArrowRight
                                  className='text-muted-foreground/70 size-3 shrink-0'
                                  aria-hidden='true'
                                />
                              )}
                              <span className='border-border/70 bg-muted/50 rounded-md border px-1.5 py-0.5 font-mono text-[11px] font-medium'>
                                {step}
                              </span>
                            </span>
                          ))}
                        </span>
                      )
                    }
                  />
                </DetailList>
              </DetailSection>
            )}

            {/* Param override */}
            {other?.po && Array.isArray(other.po) && other.po.length > 0 && (
              <DetailSection
                icon={<Settings2 className='size-3.5' />}
                label={t('Param Override')}
                badge={
                  <Badge
                    variant='secondary'
                    className='h-4 rounded-md px-1.5 font-mono text-[10px] tabular-nums'
                  >
                    {other.po.length}
                  </Badge>
                }
              >
                <div className='space-y-1.5'>
                  {other.po.filter(Boolean).map((line, idx) => {
                    const parsed = parseAuditLine(line)
                    if (!parsed) return null
                    return (
                      <div
                        key={idx}
                        className='border-border/70 bg-muted/35 dark:bg-muted/20 flex min-w-0 flex-col gap-1.5 rounded-lg border px-2.5 py-2 sm:flex-row sm:items-start sm:gap-2'
                      >
                        <StatusBadge
                          variant='neutral'
                          label={getParamOverrideActionLabel(parsed.action, t)}
                          className='shrink-0 rounded-md font-medium'
                          copyable={false}
                        />
                        <span className='text-foreground min-w-0 font-mono text-[11px] leading-relaxed break-all sm:break-words'>
                          {parsed.content}
                        </span>
                      </div>
                    )
                  })}
                </div>
              </DetailSection>
            )}

            {/* Content */}
            {details && (
              <DetailSection
                icon={<FileText className='size-3.5' />}
                label={t('Content')}
                action={
                  <CopyButton
                    value={details}
                    size='icon'
                    variant='ghost'
                    aria-label={t('Copy to clipboard')}
                    className='text-muted-foreground hover:text-foreground size-6 rounded-md'
                    iconClassName='size-3'
                  />
                }
              >
                <div className='border-border/60 bg-muted/35 dark:bg-muted/20 min-w-0 rounded-lg border p-3'>
                  <p className='text-foreground min-w-0 font-mono text-xs leading-relaxed break-all whitespace-pre-wrap sm:break-words'>
                    {details}
                  </p>
                </div>
              </DetailSection>
            )}
          </div>
        </ScrollArea>
      </DialogContent>
    </Dialog>
  )
}

function isDisplayableType(type: number): boolean {
  return [0, 2, 5, 6].includes(type)
}
