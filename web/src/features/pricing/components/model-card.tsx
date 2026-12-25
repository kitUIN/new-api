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
import { memo } from 'react'
import { Check, ChevronRight, Copy } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { GroupBadge } from '@/components/group-badge'
import { StatusBadge } from '@/components/status-badge'
import { DEFAULT_TOKEN_UNIT, getEndpointTypeLabels } from '../constants'
import { getDynamicPricingSummary } from '../lib/dynamic-price'
import { parseTags } from '../lib/filters'
import { getDisplayGroupPrice, getDisplayGroups } from '../lib/group-price'
import { isTokenBasedModel } from '../lib/model-helpers'
import {
  formatFixedPrice,
  formatGroupPrice,
  stripTrailingZeros,
} from '../lib/price'
import type { PricingModel, TokenUnit } from '../types'
import { ModelPerfBadge, type ModelPerfBadgeData } from './model-perf-badge'

export interface ModelCardProps {
  model: PricingModel
  onClick: () => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  selectedGroup?: string
  perf?: ModelPerfBadgeData
}

function formatCompactPrice(formatted: string): string {
  return formatted
    .split(' – ')
    .map((part) => stripTrailingZeros(part))
    .join(' – ')
}

export const ModelCard = memo(function ModelCard(props: ModelCardProps) {
  const { t } = useTranslation()
  const { copiedText, copyToClipboard } = useCopyToClipboard()
  const modelName = props.model.model_name || ''
  const isCopied = Boolean(modelName) && copiedText === modelName
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const priceRate = props.priceRate ?? 1
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const showRechargePrice = props.showRechargePrice ?? false
  const isTokenBased = isTokenBasedModel(props.model)
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const endpointLabels = getEndpointTypeLabels(t)
  const tags = parseTags(props.model.tags)
  const displayGroups = getDisplayGroups(props.model)
  const endpoints = props.model.supported_endpoint_types || []
  const vendorIcon = props.model.vendor_icon
    ? getLobeIcon(props.model.vendor_icon, 24)
    : null
  const initial = modelName.charAt(0).toUpperCase() || '?'
  const isDynamicPricing =
    props.model.billing_mode === 'tiered_expr' &&
    Boolean(props.model.billing_expr)
  const dynamicSummary = isDynamicPricing
    ? getDynamicPricingSummary(props.model, {
        tokenUnit,
        showRechargePrice,
        priceRate,
        usdExchangeRate,
        selectedGroup: props.selectedGroup,
      })
    : null

  const range = getDisplayGroupPrice(props.model, props.selectedGroup)
  const quote = dynamicSummary ?? range
  const prices: { label: string; value: string }[] = []
  if (dynamicSummary) {
    for (const entry of dynamicSummary.primaryEntries) {
      prices.push({
        label: t(entry.shortLabel),
        value: formatCompactPrice(entry.formatted),
      })
    }
  } else if (isTokenBased) {
    const labels = {
      input: t('Input'),
      output: t('Output'),
      cache: t('Cached'),
    }
    for (const type of ['input', 'output', 'cache'] as const) {
      if (type === 'cache' && props.model.token_prices?.cache_read == null)
        continue
      prices.push({
        label: labels[type],
        value: formatCompactPrice(
          formatGroupPrice(
            props.model,
            range,
            type,
            tokenUnit,
            showRechargePrice,
            priceRate,
            usdExchangeRate
          )
        ),
      })
    }
  } else {
    prices.push({
      label: t('Per request'),
      value: formatCompactPrice(
        formatFixedPrice(
          props.model,
          range,
          showRechargePrice,
          priceRate,
          usdExchangeRate
        )
      ),
    })
  }

  const maxRegularBadges = isDynamicPricing ? 2 : 3
  const visibleEndpoints = endpoints.slice(0, isDynamicPricing ? 1 : 2)
  const extraEndpoints = endpoints.slice(visibleEndpoints.length)
  const visibleTags = tags.slice(
    0,
    Math.max(maxRegularBadges - visibleEndpoints.length, 0)
  )
  const extraTags = tags.slice(visibleTags.length)
  const extraGroups = displayGroups.filter((group) => group !== quote.group)
  const hiddenCount =
    extraGroups.length + extraEndpoints.length + extraTags.length
  const hasAnyBadges =
    isDynamicPricing ||
    visibleEndpoints.length > 0 ||
    visibleTags.length > 0 ||
    hiddenCount > 0

  const useCompactPriceColumns =
    prices.length >= 2 &&
    prices.length <= 3 &&
    prices.every(
      (price) => price.value.length <= 9 && !price.value.includes('–')
    )

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation()
    copyToClipboard(modelName)
  }

  const handleCardClick = () => {
    const selection = window.getSelection()
    if (selection && selection.toString().length > 0) return
    props.onClick()
  }

  return (
    <article
      onClick={handleCardClick}
      className={cn(
        'group border-border/90 bg-card text-card-foreground relative flex cursor-pointer flex-col rounded-xl border p-4 shadow-[0_1px_2px_0_rgb(0_0_0/0.04)] transition-[transform,box-shadow,border-color,background-color] duration-200 sm:p-4.5',
        'hover:border-foreground/20 hover:shadow-[0_8px_20px_-6px_rgb(0_0_0/0.08)] motion-safe:sm:hover:-translate-y-px',
        'dark:border-border/80 dark:bg-card/75 dark:hover:border-foreground/20 dark:hover:bg-card dark:shadow-none dark:hover:shadow-[0_6px_18px_-6px_rgb(0_0_0/0.35)]'
      )}
    >
      {/* Header: vendor icon, model identity, quick copy */}
      <div className='flex items-start justify-between gap-2.5'>
        <div className='flex min-w-0 flex-1 items-start gap-3'>
          <div className='border-border/75 bg-muted/55 dark:border-border/60 dark:bg-muted/35 flex size-10 shrink-0 items-center justify-center rounded-md border shadow-[0_1px_2px_0_rgb(0_0_0/0.03)] dark:shadow-none'>
            {vendorIcon || (
              <span className='text-foreground/70 text-sm font-semibold'>
                {initial}
              </span>
            )}
          </div>
          <div className='flex min-h-10 min-w-0 flex-1 flex-col justify-center'>
            <h3
              className='text-foreground group-hover:text-primary line-clamp-2 font-mono text-[14.5px] leading-snug font-semibold tracking-tight break-words transition-colors'
              title={modelName}
            >
              {modelName}
            </h3>
            {props.model.vendor_name && (
              <p className='text-muted-foreground mt-0.5 truncate text-xs font-medium'>
                {props.model.vendor_name}
              </p>
            )}
          </div>
        </div>

        <Button
          type='button'
          variant='outline'
          size='icon-sm'
          onClick={handleCopy}
          className='border-border/80 bg-background/90 text-muted-foreground hover:border-border hover:bg-muted hover:text-foreground dark:bg-muted/30 shrink-0'
          title={isCopied ? t('Copied') : t('Copy')}
          aria-label={isCopied ? t('Copied') : t('Copy')}
        >
          {isCopied ? (
            <Check className='text-success size-3.5' />
          ) : (
            <Copy className='size-3.5' />
          )}
        </Button>
      </div>

      {/* Description */}
      <p
        className={cn(
          'mt-3 line-clamp-2 min-h-[2.45rem] text-[13px] leading-relaxed',
          props.model.description
            ? 'text-muted-foreground'
            : 'text-muted-foreground/75'
        )}
      >
        {props.model.description || t('No description available.')}
      </p>

      {/* Structured pricing well */}
      <div className='border-border/75 bg-muted/50 dark:border-border/60 dark:bg-muted/25 mt-3 rounded-lg border px-3 py-2.5'>
        <div className='border-border/60 mb-2 flex items-center justify-between gap-2 border-b pb-2'>
          <div className='flex min-w-0 flex-wrap items-center gap-1.5'>
            {quote.group ? (
              <>
                {quote.isMinimum && (
                  <span className='text-muted-foreground text-[11px] font-medium whitespace-nowrap'>
                    {t('Lowest price')}
                  </span>
                )}
                <GroupBadge
                  group={quote.group}
                  size='sm'
                  copyable={false}
                  className='max-w-full'
                />
              </>
            ) : (
              <StatusBadge
                label={isTokenBased ? t('Token-based') : t('Per Request')}
                variant={isTokenBased ? 'info' : 'neutral'}
                copyable={false}
                size='sm'
              />
            )}
          </div>
          <span className='text-muted-foreground shrink-0 font-mono text-[11px] font-medium whitespace-nowrap tabular-nums'>
            {isTokenBased ? `/ ${tokenUnitLabel}` : `/ ${t('request')}`}
          </span>
        </div>

        {dynamicSummary?.isSpecialExpression ? (
          <div className='border-warning/35 bg-warning/[0.08] dark:border-warning/30 dark:bg-warning/10 rounded-md border px-2.5 py-1.5'>
            <div className='text-xs font-medium text-amber-800 dark:text-amber-300'>
              {t('Special billing expression')}
            </div>
            <code className='text-muted-foreground mt-0.5 line-clamp-2 font-mono text-[11px] break-words'>
              {dynamicSummary.rawExpression}
            </code>
          </div>
        ) : prices.length === 1 ? (
          <div className='flex items-baseline justify-between gap-2'>
            <span className='text-muted-foreground text-xs font-medium'>
              {prices[0].label}
            </span>
            <span className='text-foreground font-mono text-sm font-semibold tabular-nums'>
              {prices[0].value}
            </span>
          </div>
        ) : useCompactPriceColumns ? (
          <dl
            className={cn(
              'grid gap-2',
              prices.length === 3 ? 'grid-cols-3' : 'grid-cols-2'
            )}
          >
            {prices.map((price) => (
              <div
                key={price.label}
                className='not-first:border-border/60 min-w-0 not-first:border-l not-first:pl-2.5'
              >
                <dt className='text-muted-foreground truncate text-[11px] leading-tight font-medium'>
                  {price.label}
                </dt>
                <dd
                  className='text-foreground mt-1 truncate font-mono text-[13px] leading-tight font-semibold tabular-nums'
                  title={price.value}
                >
                  {price.value}
                </dd>
              </div>
            ))}
          </dl>
        ) : (
          <dl className='space-y-1.5 text-xs'>
            {prices.map((price) => (
              <div
                key={price.label}
                className='flex flex-wrap items-baseline justify-between gap-x-2'
              >
                <dt className='text-muted-foreground font-medium'>
                  {price.label}
                </dt>
                <dd className='text-foreground ml-auto text-right font-mono font-semibold tabular-nums'>
                  {price.value}
                </dd>
              </div>
            ))}
          </dl>
        )}
      </div>

      {/* Badges: dynamic pricing, endpoints, model tags */}
      {hasAnyBadges && (
        <div className='mt-3 flex flex-wrap items-center gap-1.5'>
          {isDynamicPricing && (
            <StatusBadge
              label={t('Dynamic Pricing')}
              variant='warning'
              copyable={false}
              size='sm'
            />
          )}
          {visibleEndpoints.map((endpoint) => (
            <Badge
              key={`ep-${endpoint}`}
              variant='outline'
              className='border-border/80 bg-background text-foreground/80 dark:border-border/70 dark:bg-muted/30 dark:text-muted-foreground h-5 px-2 text-[11px] font-medium'
            >
              {endpointLabels[endpoint as keyof typeof endpointLabels] ??
                endpoint}
            </Badge>
          ))}
          {visibleTags.map((tag) => (
            <Badge
              key={`tag-${tag}`}
              variant='secondary'
              className='bg-muted text-foreground/80 dark:bg-muted/75 dark:text-foreground/85 h-5 px-2 text-[11px] font-medium'
            >
              {tag}
            </Badge>
          ))}
          {hiddenCount > 0 && (
            <TooltipProvider delay={200}>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <span
                      onClick={(e) => e.stopPropagation()}
                      className='inline-flex'
                    />
                  }
                >
                  <Badge
                    variant='outline'
                    className='border-border/80 text-muted-foreground h-5 border-dashed bg-transparent px-1.5 font-mono text-[11px] font-medium tabular-nums'
                  >
                    +{hiddenCount}
                  </Badge>
                </TooltipTrigger>
                <TooltipContent side='top' className='block max-w-xs space-y-1'>
                  {extraEndpoints.length > 0 && (
                    <div className='text-xs'>
                      <span className='opacity-75'>{t('Endpoints')}: </span>
                      <span>
                        {extraEndpoints
                          .map(
                            (ep) =>
                              endpointLabels[
                                ep as keyof typeof endpointLabels
                              ] ?? ep
                          )
                          .join(', ')}
                      </span>
                    </div>
                  )}
                  {extraTags.length > 0 && (
                    <div className='text-xs'>
                      <span className='opacity-75'>{t('Tags')}: </span>
                      <span>{extraTags.join(', ')}</span>
                    </div>
                  )}
                  {extraGroups.length > 0 && (
                    <div className='text-xs'>
                      <span className='opacity-75'>{t('Groups')}: </span>
                      <span>{extraGroups.join(', ')}</span>
                    </div>
                  )}
                </TooltipContent>
              </Tooltip>
            </TooltipProvider>
          )}
        </div>
      )}

      {/* Footer: aligned across cards in each grid row */}
      <div className='mt-auto pt-3'>
        <div className='border-border/60 flex items-center justify-between gap-2 border-t pt-2.5'>
          <div className='flex min-w-0 items-center'>
            {props.perf ? (
              <ModelPerfBadge perf={props.perf} />
            ) : (
              <StatusBadge
                label={isTokenBased ? t('Token-based') : t('Per Request')}
                variant={isTokenBased ? 'info' : 'neutral'}
                copyable={false}
                size='sm'
              />
            )}
          </div>

          <button
            type='button'
            onClick={(e) => {
              e.stopPropagation()
              props.onClick()
            }}
            className='text-muted-foreground group-hover:text-foreground focus-visible:ring-ring inline-flex shrink-0 items-center gap-0.5 rounded-md px-1.5 py-0.5 text-xs font-medium transition-colors focus-visible:ring-2 focus-visible:outline-none'
          >
            <span>{t('Details')}</span>
            <ChevronRight className='size-3.5 transition-transform duration-200 group-hover:translate-x-0.5' />
          </button>
        </div>
      </div>
    </article>
  )
})
