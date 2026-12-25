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
import dayjs from 'dayjs'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Progress } from '@/components/ui/progress'
import { StatusBadge } from '@/components/status-badge'
import type { Channel, FingerprintResult } from '../../types'

const TOTAL_SAMPLES = 3

function Result({
  tag,
  result,
}: {
  tag: string
  result: FingerprintResult
}) {
  const { t, i18n } = useTranslation()

  const hasPrediction =
    (result.decision === 'scored' || result.decision === 'partial') &&
    Boolean(result.prediction)
  const isModelMismatch =
    hasPrediction &&
    result.prediction!.trim().toLowerCase() !==
      result.model.trim().toLowerCase()

  const decisionMeta = (() => {
    switch (result.decision) {
      case 'scored':
        return isModelMismatch
          ? {
              summary: t('channels.fingerprint.closest', {
                model: result.prediction,
              }),
              badge: t('channels.fingerprint.status.mismatch'),
              variant: 'danger' as const,
            }
          : {
              summary: t('channels.fingerprint.closest', {
                model: result.prediction,
              }),
              badge: t('channels.fingerprint.status.scored'),
              variant: 'success' as const,
            }
      case 'partial':
        return isModelMismatch
          ? {
              summary: t('channels.fingerprint.closest', {
                model: result.prediction,
              }),
              badge: t('channels.fingerprint.status.mismatch'),
              variant: 'danger' as const,
            }
          : {
              summary: t('channels.fingerprint.closest', {
                model: result.prediction,
              }),
              badge: t('channels.fingerprint.status.partial'),
              variant: 'warning' as const,
            }
      case 'not_model':
        return {
          summary: t('channels.fingerprint.notModel'),
          badge: t('channels.fingerprint.status.notModel'),
          variant: 'danger' as const,
        }
      case 'unscorable':
        return {
          summary: t('channels.fingerprint.unscorable'),
          badge: t('channels.fingerprint.status.error'),
          variant: 'warning' as const,
        }
      case 'invalid_model':
        return {
          summary: t('channels.fingerprint.invalidModel'),
          badge: t('channels.fingerprint.status.error'),
          variant: 'danger' as const,
        }
      case 'reference_error':
        return {
          summary: t('channels.fingerprint.referenceError'),
          badge: t('channels.fingerprint.status.error'),
          variant: 'danger' as const,
        }
      case 'request_error':
        return {
          summary: t('channels.fingerprint.requestError'),
          badge: t('channels.fingerprint.status.error'),
          variant: 'danger' as const,
        }
      default:
        return {
          summary: t('channels.fingerprint.detectorError'),
          badge: t('channels.fingerprint.status.error'),
          variant: 'danger' as const,
        }
    }
  })()

  const usedOutputs = Math.max(0, Math.min(TOTAL_SAMPLES, result.used_outputs))
  const probabilityPercent =
    result.probability != null
      ? Math.max(0, Math.min(100, result.probability * 100))
      : null
  const progressVariant = isModelMismatch
    ? 'destructive'
    : probabilityPercent != null && probabilityPercent >= 80
      ? 'success'
      : probabilityPercent != null && probabilityPercent >= 50
        ? 'warning'
        : 'destructive'

  return (
    <div
      className={cn(
        'min-w-0 space-y-2.5 rounded-lg border p-3.5',
        isModelMismatch && 'border-destructive/40 bg-destructive/5'
      )}
    >
      <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
        <div className='text-muted-foreground flex min-w-0 items-center gap-1.5'>
          <span className='text-foreground font-medium'>{tag}</span>
          <span>·</span>
          <span className='truncate font-mono'>{result.model}</span>
        </div>
        <span className='text-muted-foreground shrink-0 tabular-nums'>
          {dayjs.unix(result.tested_at).format('YYYY-MM-DD HH:mm:ss')}
        </span>
      </div>

      <div className='flex items-start justify-between gap-2'>
        <span
          className={cn(
            'text-sm leading-snug font-medium wrap-anywhere',
            isModelMismatch && 'text-destructive'
          )}
        >
          {decisionMeta.summary}
        </span>
        <StatusBadge
          label={decisionMeta.badge}
          variant={decisionMeta.variant}
          size='sm'
          copyable={false}
        />
      </div>

      {isModelMismatch && (
        <div className='text-destructive/90 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs'>
          <span>
            {t('channels.fingerprint.expectedModel')}:{' '}
            <code className='font-mono'>{result.model}</code>
          </span>
          <span>→</span>
          <span>
            {t('channels.fingerprint.matchedModel')}:{' '}
            <code className='font-mono font-medium'>{result.prediction}</code>
          </span>
        </div>
      )}

      {result.prediction && (
        <div
          className={cn(
            'space-y-2.5 rounded-md px-3 py-2.5',
            isModelMismatch ? 'bg-destructive/8' : 'bg-muted/35'
          )}
        >
          <div className='flex items-center justify-between gap-3 text-xs'>
            <span className='text-muted-foreground'>
              {t('channels.fingerprint.samplesLabel')}
            </span>
            <div className='flex items-center gap-2'>
              <div className='flex items-center gap-1' aria-hidden='true'>
                {Array.from({ length: TOTAL_SAMPLES }).map((_, index) => (
                  <span
                    key={index}
                    className={cn(
                      'h-1.5 w-3.5 rounded-full transition-colors',
                      index < usedOutputs
                        ? isModelMismatch
                          ? 'bg-destructive'
                          : result.decision === 'scored'
                            ? 'bg-success'
                            : 'bg-warning'
                        : 'bg-muted-foreground/20'
                    )}
                  />
                ))}
              </div>
              <span className='text-foreground font-medium tabular-nums'>
                {usedOutputs}/{TOTAL_SAMPLES}
              </span>
            </div>
          </div>

          {result.probability != null && probabilityPercent != null && (
            <div className='space-y-1.5'>
              <div className='flex items-center justify-between gap-3 text-xs'>
                <span className='text-muted-foreground'>
                  {t('channels.fingerprint.confidenceLabel')}
                </span>
                <span
                  className={cn(
                    'font-medium tabular-nums',
                    isModelMismatch ? 'text-destructive' : 'text-foreground'
                  )}
                >
                  {result.probability.toLocaleString(i18n.language, {
                    style: 'percent',
                    maximumFractionDigits: 1,
                  })}
                </span>
              </div>
              <Progress
                value={probabilityPercent}
                variant={progressVariant}
                className='gap-0'
              />
            </div>
          )}
        </div>
      )}
    </div>
  )
}

export function FingerprintResults({
  state,
}: {
  state: Channel['fingerprint']
}) {
  const { t } = useTranslation()
  if (!state?.manual && !state?.scheduled) {
    return (
      <div className='text-muted-foreground rounded-lg border border-dashed px-4 py-6 text-center text-xs'>
        {t('channels.detector.empty')}
      </div>
    )
  }
  return (
    <div aria-live='polite' className='grid min-w-0 gap-2.5'>
      {state.manual && (
        <Result
          tag={t('channels.detector.manualTag')}
          result={state.manual}
        />
      )}
      {state.scheduled && (
        <Result
          tag={t('channels.detector.scheduledTag')}
          result={state.scheduled}
        />
      )}
    </div>
  )
}
