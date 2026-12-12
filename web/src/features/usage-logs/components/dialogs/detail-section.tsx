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
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { CopyButton } from '@/components/copy-button'

export type DetailSectionVariant = 'default' | 'danger' | 'warning'

interface DetailSectionProps {
  icon?: ReactNode
  label: ReactNode
  ariaLabel?: string
  badge?: ReactNode
  action?: ReactNode
  variant?: DetailSectionVariant
  className?: string
  bodyClassName?: string
  children: ReactNode
}

export function DetailSection({
  icon,
  label,
  ariaLabel,
  badge,
  action,
  variant = 'default',
  className,
  bodyClassName,
  children,
}: DetailSectionProps) {
  const isDanger = variant === 'danger'
  const isWarning = variant === 'warning'
  const resolvedAriaLabel =
    ariaLabel ?? (typeof label === 'string' ? label : undefined)

  return (
    <section
      aria-label={resolvedAriaLabel}
      className={cn(
        'min-w-0 overflow-hidden rounded-xl border transition-colors',
        isDanger
          ? 'border-destructive/25 bg-destructive/[0.025] dark:border-destructive/35 dark:bg-destructive/10 shadow-[0_1px_2px_0_rgb(0_0_0/0.02)] dark:shadow-none'
          : isWarning
            ? 'border-warning/35 bg-warning/[0.04] dark:border-warning/35 dark:bg-warning/10 shadow-[0_1px_2px_0_rgb(0_0_0/0.02)] dark:shadow-none'
            : 'border-border/80 bg-card dark:border-border/70 dark:bg-card/55 shadow-[0_1px_2px_0_rgb(0_0_0/0.03)] dark:shadow-none',
        className
      )}
    >
      <header
        className={cn(
          'flex min-w-0 items-center justify-between gap-2 border-b px-3.5 py-2 max-sm:px-3',
          isDanger
            ? 'border-destructive/20 bg-destructive/[0.06] dark:border-destructive/25 dark:bg-destructive/15'
            : isWarning
              ? 'border-warning/25 bg-warning/[0.08] dark:border-warning/25 dark:bg-warning/15'
              : 'border-border/60 bg-muted/45 dark:bg-muted/25'
        )}
      >
        <div className='flex min-w-0 items-center gap-2'>
          {icon && (
            <span
              className={cn(
                'inline-flex shrink-0 items-center justify-center',
                isDanger
                  ? 'text-destructive'
                  : isWarning
                    ? 'text-warning'
                    : 'text-muted-foreground'
              )}
              aria-hidden='true'
            >
              {icon}
            </span>
          )}
          <h3
            className={cn(
              'truncate text-xs font-semibold tracking-tight',
              isDanger
                ? 'text-destructive'
                : isWarning
                  ? 'text-warning'
                  : 'text-foreground'
            )}
          >
            {label}
          </h3>
          {badge}
        </div>
        {action && (
          <div className='flex shrink-0 items-center gap-1'>{action}</div>
        )}
      </header>
      <div
        className={cn(
          'min-w-0 px-3.5 py-2.5 max-sm:px-3 max-sm:py-2',
          bodyClassName
        )}
      >
        {children}
      </div>
    </section>
  )
}

export function DetailList(props: { className?: string; children: ReactNode }) {
  return (
    <div className={cn('divide-border/50 min-w-0 divide-y', props.className)}>
      {props.children}
    </div>
  )
}

interface DetailRowProps {
  label: ReactNode
  value: ReactNode
  mono?: boolean
  muted?: boolean
  align?: 'start' | 'end'
  emphasize?: boolean
  copyValue?: string
  copyLabel?: string
  className?: string
}

export function DetailRow({
  label,
  value,
  mono,
  muted,
  align = 'start',
  emphasize,
  copyValue,
  copyLabel,
  className,
}: DetailRowProps) {
  const { t } = useTranslation()

  if (emphasize) {
    return (
      <div
        className={cn(
          'border-border/70 bg-muted/40 dark:bg-muted/25 -mx-3.5 mt-1.5 -mb-2.5 flex min-w-0 items-center justify-between gap-3 border-t px-3.5 py-2.5 text-xs max-sm:-mx-3 max-sm:-mb-2 max-sm:px-3',
          className
        )}
      >
        <span className='text-foreground font-semibold'>{label}</span>
        <span
          className={cn(
            'text-foreground min-w-0 text-right font-semibold break-words tabular-nums',
            mono && 'font-mono'
          )}
        >
          {value}
        </span>
      </div>
    )
  }

  if (align === 'end') {
    return (
      <div
        className={cn(
          'flex min-w-0 items-center justify-between gap-3 py-1.5 text-xs first:pt-0 last:pb-0',
          className
        )}
      >
        <span className='text-muted-foreground min-w-0 shrink-0 leading-5'>
          {label}
        </span>
        <span
          className={cn(
            'min-w-0 text-right leading-5 font-medium break-words tabular-nums',
            mono && 'font-mono',
            muted ? 'text-muted-foreground font-normal' : 'text-foreground'
          )}
        >
          {value}
        </span>
      </div>
    )
  }

  return (
    <div
      className={cn(
        'grid min-w-0 grid-cols-1 gap-0.5 py-1.5 text-xs first:pt-0 last:pb-0 sm:grid-cols-[8.5rem_minmax(0,1fr)] sm:items-baseline sm:gap-3',
        className
      )}
    >
      <span className='text-muted-foreground min-w-0 leading-5'>{label}</span>
      <div className='flex min-w-0 items-start gap-1.5'>
        <span
          className={cn(
            'max-w-full min-w-0 flex-1 leading-5 break-all sm:break-words',
            mono && 'font-mono tabular-nums',
            muted ? 'text-muted-foreground' : 'text-foreground'
          )}
        >
          {value}
        </span>
        {copyValue && (
          <CopyButton
            value={copyValue}
            size='icon'
            variant='ghost'
            aria-label={
              copyLabel ??
              `${t('Copy')}: ${typeof label === 'string' ? label : ''}`.trim()
            }
            className='text-muted-foreground hover:text-foreground hover:bg-muted/80 -my-0.5 size-5 shrink-0 rounded-md'
            iconClassName='size-3'
          />
        )}
      </div>
    </div>
  )
}
