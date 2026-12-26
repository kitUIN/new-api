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
import { useLayoutEffect, useRef, useState } from 'react'
import dayjs from 'dayjs'
import { ArrowRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { dotColorMap } from '@/components/status-badge'
import {
  detectorDecision,
  detectorRecords,
  type DetectorSource,
} from '../../lib/detector-history'
import type { Channel, ChannelDetector } from '../../types'
import { DegradationResultCard } from './degradation-results'
import { FingerprintResultCard } from './fingerprint-results'

const sources = ['all', 'manual', 'scheduled'] as const

export function DetectorHistory(props: { state: Channel[ChannelDetector] }) {
  const { t } = useTranslation()
  const [source, setSource] = useState<DetectorSource>('all')
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const rows = detectorRecords(props.state, source)
  const selected = rows.find((row) => row.id === selectedId) ?? rows.at(-1)
  const activeDot = useRef<HTMLButtonElement>(null)
  const labels = {
    all: t('All'),
    manual: t('channels.detector.manualTag'),
    scheduled: t('channels.detector.scheduledTag'),
  }
  const legend = {
    success: t('Normal'),
    danger: t('Abnormal'),
    warning: t('Inconclusive'),
  } as const

  // Scroll only the timeline, without moving the dialog on mobile.
  useLayoutEffect(() => {
    const dot = activeDot.current
    const bar = dot?.parentElement
    if (!dot || !bar) return
    const reveal = () => {
      if (dot.offsetLeft < bar.scrollLeft) bar.scrollLeft = dot.offsetLeft
      const right = dot.offsetLeft + dot.offsetWidth
      if (right > bar.scrollLeft + bar.clientWidth) {
        bar.scrollLeft = right - bar.clientWidth
      }
    }
    reveal()
    const observer = new ResizeObserver(reveal)
    observer.observe(bar)
    return () => observer.disconnect()
  }, [selected?.id, rows.length, source])

  const tag = selected?.scheduled ? labels.scheduled : labels.manual
  return (
    <section className='min-w-0 space-y-3 lg:col-start-2 lg:row-span-2 lg:row-start-1 lg:border-l lg:pl-5'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <h3 className='flex items-center gap-2 text-sm font-medium'>
          {t('Check history')}
          <span className='text-muted-foreground text-xs font-normal tabular-nums'>
            {rows.length}
          </span>
        </h3>
        <div className='bg-muted flex rounded-lg p-0.5'>
          {sources.map((key) => (
            <button
              key={key}
              type='button'
              aria-pressed={key === source}
              onClick={() => {
                setSource(key)
                setSelectedId(null)
              }}
              className='text-muted-foreground hover:text-foreground focus-visible:ring-ring aria-pressed:bg-background aria-pressed:text-foreground min-h-7 cursor-pointer rounded-md px-2.5 text-xs transition-colors outline-none focus-visible:ring-2 aria-pressed:shadow-xs'
            >
              {labels[key]}
            </button>
          ))}
        </div>
      </div>
      {selected ? (
        <>
          <div>
            <div
              role='group'
              aria-label={t('Check history')}
              className='relative flex snap-x snap-mandatory overflow-x-auto'
            >
              {rows.map((row, index) => {
                const meta = detectorDecision(row.result, t)
                const active = row.id === selected.id
                const time = dayjs
                  .unix(row.result.tested_at)
                  .format('MM-DD HH:mm:ss')
                const label = [
                  time,
                  row.scheduled ? labels.scheduled : labels.manual,
                  row.result.model,
                  meta.badge,
                ].join(' · ')
                return (
                  <Tooltip key={row.id} disableHoverablePopup>
                    <TooltipTrigger
                      render={
                        <button
                          type='button'
                          ref={active ? activeDot : undefined}
                          aria-label={label}
                          aria-pressed={active}
                          tabIndex={active ? 0 : -1}
                          onClick={() => setSelectedId(row.id)}
                          onKeyDown={(event) => {
                            const keys: Record<string, number> = {
                              ArrowLeft: index - 1,
                              ArrowRight: index + 1,
                              Home: 0,
                              End: rows.length - 1,
                            }
                            const next = keys[event.key]
                            if (next === undefined) return
                            event.preventDefault()
                            if (!rows[next]) return
                            setSelectedId(rows[next].id)
                            const target =
                              event.currentTarget.parentElement?.children[next]
                            if (target instanceof HTMLButtonElement)
                              target.focus()
                          }}
                          className='group focus-visible:ring-ring flex h-10 max-w-9 min-w-[10%] flex-1 cursor-pointer snap-start items-center justify-center rounded-md outline-none focus-visible:ring-2 focus-visible:ring-inset sm:h-8 sm:min-w-[5%]'
                        >
                          <span
                            className={cn(
                              'ring-offset-background group-hover:ring-foreground/30 size-2.5 rounded-full ring-offset-2 transition-shadow group-hover:ring-2',
                              dotColorMap[meta.variant],
                              active &&
                                'ring-foreground group-hover:ring-foreground ring-2'
                            )}
                          />
                        </button>
                      }
                    />
                    <TooltipContent
                      side='bottom'
                      className='pointer-events-none wrap-anywhere'
                    >
                      {label}
                    </TooltipContent>
                  </Tooltip>
                )
              })}
            </div>
            <div className='text-muted-foreground mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px]'>
              {(['success', 'danger', 'warning'] as const).map((variant) => (
                <span
                  key={variant}
                  className='inline-flex items-center gap-1.5'
                >
                  <span
                    className={cn(
                      'size-1.5 rounded-full',
                      dotColorMap[variant]
                    )}
                  />
                  {legend[variant]}
                </span>
              ))}
              <button
                type='button'
                className='hover:text-foreground focus-visible:ring-ring -my-1 ml-auto inline-flex cursor-pointer items-center gap-1 rounded-sm py-1 pl-2 outline-none focus-visible:ring-2'
                onClick={() => {
                  setSelectedId(null)
                  const bar = activeDot.current?.parentElement
                  bar?.scrollTo({ left: bar.scrollWidth })
                }}
              >
                {t('Latest')} <ArrowRight className='size-3' aria-hidden />
              </button>
            </div>
          </div>
          <div aria-live='polite'>
            {'used_outputs' in selected.result ? (
              <FingerprintResultCard
                key={selected.id}
                tag={tag}
                result={selected.result}
              />
            ) : (
              <DegradationResultCard
                key={selected.id}
                tag={tag}
                result={selected.result}
              />
            )}
          </div>
        </>
      ) : (
        <div className='text-muted-foreground rounded-lg border border-dashed px-4 py-6 text-center text-xs'>
          {t('channels.detector.empty')}
        </div>
      )}
    </section>
  )
}
