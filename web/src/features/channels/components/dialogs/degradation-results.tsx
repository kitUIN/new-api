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
import { Fragment } from 'react'
import dayjs from 'dayjs'
import { ArrowRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { StatusBadge } from '@/components/status-badge'
import type { Channel, DegradationResult } from '../../types'

function renderHighlightedReply(reply: string, expected: string) {
  if (!expected) return { node: reply, matchCount: 0 }
  const parts = reply.split(expected)
  const matchCount = parts.length - 1
  if (matchCount === 0) return { node: reply, matchCount: 0 }
  return {
    matchCount,
    node: parts.map((part, index) => (
      <Fragment key={index}>
        {part}
        {index < matchCount && (
          <mark className='bg-success/15 text-success rounded-sm px-0.5 font-medium'>
            {expected}
          </mark>
        )}
      </Fragment>
    )),
  }
}

function Result({
  tag,
  result,
}: {
  tag: string
  result: DegradationResult
}) {
  const { t } = useTranslation()

  const decisionMeta = (() => {
    switch (result.decision) {
      case 'passed':
        return {
          summary: t('channels.degradation.passed'),
          badge: t('channels.degradation.status.passed'),
          variant: 'success' as const,
        }
      case 'mismatch':
        return {
          summary: t('channels.degradation.mismatch'),
          badge: t('channels.degradation.status.mismatch'),
          variant: 'danger' as const,
        }
      case 'invalid_model':
        return {
          summary: t('channels.fingerprint.invalidModel'),
          badge: t('channels.degradation.status.error'),
          variant: 'danger' as const,
        }
      case 'request_error':
        return {
          summary: t('channels.fingerprint.requestError'),
          badge: t('channels.degradation.status.error'),
          variant: 'danger' as const,
        }
      default:
        return {
          summary: t('channels.degradation.detectorError'),
          badge: t('channels.degradation.status.error'),
          variant: 'danger' as const,
        }
    }
  })()

  const checkMeta = {
    passed: {
      label: t('channels.degradation.hit'),
      variant: 'success' as const,
    },
    mismatch: {
      label: t('channels.degradation.miss'),
      variant: 'danger' as const,
    },
    request_error: {
      label: t('channels.degradation.requestError'),
      variant: 'warning' as const,
    },
  }

  return (
    <div
      className={cn(
        'min-w-0 space-y-2.5 rounded-lg border p-3.5',
        result.decision === 'mismatch' &&
          'border-destructive/40 bg-destructive/5'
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

      <div className='flex items-center justify-between gap-2'>
        <span
          className={cn(
            'truncate text-sm font-medium',
            result.decision === 'mismatch' && 'text-destructive'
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

      {result.checks && result.checks.length > 0 && (
        <div
          className={cn(
            'divide-border/60 divide-y rounded-md px-3',
            result.decision === 'mismatch' ? 'bg-destructive/5' : 'bg-muted/35'
          )}
        >
          {result.checks.map((check) => {
            const meta = checkMeta[check.status]
            const highlighted =
              check.reply != null && check.reply !== ''
                ? renderHighlightedReply(check.reply, check.expected)
                : null
            return (
              <div key={check.prompt} className='space-y-2 py-2.5 text-xs'>
                <div className='flex items-center justify-between gap-3'>
                  <div className='flex min-w-0 flex-wrap items-center gap-1.5'>
                    <span className='text-foreground'>{check.prompt}</span>
                    <ArrowRight className='text-muted-foreground size-3 shrink-0' />
                    <code className='text-muted-foreground font-mono'>
                      {check.expected}
                    </code>
                    {highlighted && highlighted.matchCount > 0 && (
                      <span className='text-success text-[11px] tabular-nums'>
                        {t('channels.degradation.matchCount', {
                          count: highlighted.matchCount,
                        })}
                      </span>
                    )}
                  </div>
                  <StatusBadge
                    label={meta.label}
                    variant={meta.variant}
                    size='sm'
                    copyable={false}
                  />
                </div>

                {highlighted && (
                  <div className='space-y-1'>
                    <div className='text-muted-foreground text-[11px]'>
                      {t('channels.degradation.rawReply')}
                    </div>
                    <pre className='bg-background/80 border-border/60 text-foreground/90 max-h-36 overflow-y-auto rounded-md border px-2.5 py-2 font-mono text-[11px] leading-relaxed wrap-anywhere whitespace-pre-wrap'>
                      {highlighted.node}
                    </pre>
                    {check.truncated && (
                      <p className='text-muted-foreground text-[11px]'>
                        {t('channels.degradation.truncatedHint')}
                      </p>
                    )}
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

export function DegradationResults(props: { state: Channel['degradation'] }) {
  const { t } = useTranslation()
  const state = props.state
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
