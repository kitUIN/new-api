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
import { useState } from 'react'
import { ChevronRight, Info, Timer } from 'lucide-react'
import { motion, useReducedMotion } from 'motion/react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { buildRelayTiming } from '../../lib/relay-timing'
import type { LogOtherData } from '../../types'
import { DetailSection } from './detail-section'

export function RelayTimingSection(props: { other: LogOtherData | null }) {
  const { t } = useTranslation()
  const reduceMotion = useReducedMotion()
  const [hoveredSegment, setHoveredSegment] = useState<number | null>(null)
  const other = props.other
  if (!other) return null
  const timing = buildRelayTiming(other, t)
  if (!timing) return null
  const { segments, timestamps, timelineEnd, legacyTiming, durationOnly } =
    timing
  const spans = segments.flatMap((segment, index) =>
    segment.spans.map((span) => ({ segment, index, span }))
  )

  return (
    <DetailSection
      icon={<Timer className='size-3.5' />}
      label={t('Relay Timing')}
      action={
        timelineEnd > 0 ? (
          <Badge
            variant='secondary'
            className='h-5 rounded-md px-1.5 font-mono text-[11px] tabular-nums'
          >
            {timelineEnd}ms
          </Badge>
        ) : undefined
      }
      bodyClassName='flex flex-col gap-3'
    >
      <p className='text-muted-foreground text-[11px] leading-relaxed'>
        {t('Relay Timing Timeline Hint')}
        {durationOnly && <> {t('usageLogs.queueDurationOnly')}</>}
      </p>
      {legacyTiming && (
        <div className='border-warning/30 bg-warning/10 text-warning flex items-start gap-2 rounded-lg border px-2.5 py-1.5 text-[11px] leading-relaxed'>
          <Info className='mt-0.5 size-3.5 shrink-0' aria-hidden='true' />
          <span>
            {t(
              '旧日志未准确记录上游首字和结束时间，相关耗时无法恢复。请查看更新后产生的新日志。'
            )}
          </span>
        </div>
      )}
      {timelineEnd > 0 && (
        <div aria-hidden='true'>
          <div
            key={other.request_start_at}
            className='bg-muted/70 ring-border/70 dark:bg-muted/50 relative h-7 overflow-hidden rounded-lg ring-1 ring-inset'
          >
            {spans.map(({ segment, index, span }) => (
              <div
                key={`${index}-${span.start}`}
                className='border-card/40 absolute top-0 h-full overflow-hidden border-r transition-opacity duration-150 last:border-r-0 motion-reduce:transition-none'
                title={`${segment.label}: ${segment.display}`}
                onMouseEnter={() => setHoveredSegment(index)}
                onMouseLeave={() => setHoveredSegment(null)}
                style={{
                  left: `${(span.start / timelineEnd) * 100}%`,
                  width: `${(span.elapsed / timelineEnd) * 100}%`,
                  opacity:
                    hoveredSegment === null || hoveredSegment === index
                      ? 1
                      : 0.2,
                }}
              >
                <motion.div
                  className='h-full origin-left'
                  initial={reduceMotion ? false : { scaleX: 0 }}
                  animate={{
                    scaleX: 1,
                  }}
                  transition={{
                    scaleX: {
                      duration: reduceMotion ? 0 : 0.32,
                      delay: reduceMotion ? 0 : index * 0.045,
                      ease: [0.22, 1, 0.36, 1],
                    },
                  }}
                  style={{ backgroundColor: segment.color }}
                />
              </div>
            ))}
          </div>
          <div className='text-muted-foreground mt-1.5 flex justify-between font-mono text-[11px] tabular-nums'>
            <span>0ms</span>
            <span>{timelineEnd}ms</span>
          </div>
        </div>
      )}
      <ol className='grid list-none grid-cols-1 gap-1.5 text-xs sm:grid-cols-2'>
        {segments.map((segment, index) => (
          <motion.li
            key={segment.label}
            tabIndex={0}
            aria-label={`${segment.label}: ${segment.display}`}
            className={cn(
              'focus-visible:ring-ring flex min-w-0 items-center gap-2 rounded-lg border px-2.5 py-1.5 transition-colors outline-none focus-visible:ring-2',
              hoveredSegment === index
                ? 'border-border/80 bg-muted/50 dark:bg-muted/35'
                : 'border-border/50 bg-muted/25 hover:border-border/80 hover:bg-muted/45 dark:bg-muted/15 dark:hover:bg-muted/30'
            )}
            onMouseEnter={() => setHoveredSegment(index)}
            onMouseLeave={() => setHoveredSegment(null)}
            onFocus={() => setHoveredSegment(index)}
            onBlur={() => setHoveredSegment(null)}
            initial={reduceMotion ? false : { y: 4 }}
            animate={{
              opacity:
                hoveredSegment === null || hoveredSegment === index ? 1 : 0.45,
              y: 0,
            }}
            transition={{
              y: {
                duration: reduceMotion ? 0 : 0.24,
                delay: reduceMotion ? 0 : index * 0.045,
              },
              opacity: { duration: reduceMotion ? 0 : 0.16 },
            }}
          >
            <span
              className='size-2.5 shrink-0 rounded-full'
              style={{ backgroundColor: segment.color }}
              aria-hidden='true'
            />
            <span className='text-foreground/90 min-w-0 flex-1 leading-snug break-words'>
              <span className='text-muted-foreground mr-1 font-mono text-[11px]'>
                {index + 1}.
              </span>
              {segment.label}
            </span>
            <span className='flex shrink-0 items-baseline gap-1.5 font-mono tabular-nums'>
              {segment.sharePercent !== null && (
                <span className='text-muted-foreground text-[10px]'>
                  {segment.sharePercent}%
                </span>
              )}
              <span className='text-foreground font-medium'>
                {segment.display}
              </span>
            </span>
          </motion.li>
        ))}
      </ol>
      {timestamps.length > 0 && (
        <details className='group border-border/60 border-t pt-2.5'>
          <summary className='text-muted-foreground hover:text-foreground inline-flex cursor-pointer list-none items-center gap-1 rounded-md text-xs font-medium transition-colors focus-visible:outline-2 [&::-webkit-details-marker]:hidden'>
            <ChevronRight
              className='size-3.5 transition-transform duration-150 group-open:rotate-90'
              aria-hidden='true'
            />
            {t('Timing Timestamps')}
          </summary>
          <dl className='border-border/60 bg-muted/30 divide-border/50 dark:bg-muted/20 mt-2 divide-y rounded-lg border px-2.5 py-1 text-xs'>
            {timestamps.map((row) => (
              <div
                key={row.label}
                className='flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-1.5'
              >
                <dt className='text-muted-foreground'>{row.label}</dt>
                <dd className='text-foreground font-mono break-all tabular-nums'>
                  {row.value}
                </dd>
              </div>
            ))}
          </dl>
        </details>
      )}
    </DetailSection>
  )
}
