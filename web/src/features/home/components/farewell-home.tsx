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
import { Link } from '@tanstack/react-router'
import {
  ArrowRight,
  DoorOpen,
  Hourglass,
  ReceiptText,
  UtensilsCrossed,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { SiAlipay } from 'react-icons/si'
import { useAuthStore } from '@/stores/auth-store'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { LanguageSwitcher } from '@/components/language-switcher'
import { SystemBrand } from '@/components/layout'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { ThemeSwitch } from '@/components/theme-switch'

const banquetItems = [
  {
    index: '01',
    icon: UtensilsCrossed,
    titleKey: 'The delicacies are gone',
    descriptionKey:
      'Every prized dish was devoured long ago, leaving only scraps and a messy table behind.',
    iconClassName: 'text-primary',
    badgeClassName:
      'border-primary/20 bg-primary/[0.06] dark:border-primary/25 dark:bg-primary/10',
  },
  {
    index: '02',
    icon: DoorOpen,
    titleKey: 'The wise slipped out quietly',
    descriptionKey:
      'Those who ate their fill left silently, while latecomers kept tapping their bowls for the next course.',
    iconClassName: 'text-info',
    badgeClassName:
      'border-info/25 bg-info/[0.08] dark:border-info/30 dark:bg-info/12',
  },
  {
    index: '03',
    icon: ReceiptText,
    titleKey: 'The hefty bill has arrived',
    descriptionKey:
      'Someone always has to foot the tab for a feast, and unfortunately the last one at the table pays again.',
    iconClassName: 'text-warning',
    badgeClassName:
      'border-warning/30 bg-warning/[0.1] dark:border-warning/30 dark:bg-warning/12',
  },
] as const

const themeHighlightText =
  'bg-[linear-gradient(115deg,color-mix(in_oklch,var(--primary)_82%,var(--foreground))_0%,var(--info)_100%)] bg-clip-text text-transparent'

const farewellSentenceKeys = [
  'The delicacies were eaten long ago, leaving only a table in complete shambles.',
  'The clever ones ate their fill and slipped away quietly, while you stayed behind oblivious and unwilling to leave.',
  'Still tapping your bowl loudly with chopsticks, fantasizing about the next lavish main course.',
  'Only to be greeted in the end by the staggering bill for the entire feast.',
] as const

const quoteSentenceKeys = [
  'Someone always has to pay for the feast,',
  'and unfortunately, this time it is you who pays again.',
] as const

function DreamDoor() {
  return (
    <div
      aria-hidden='true'
      className='relative mx-auto flex h-44 w-full max-w-[340px] items-center justify-center sm:h-48 sm:max-w-[380px]'
    >
      {/* Subtle ambient halo behind the portal */}
      <div
        className='pointer-events-none absolute top-1/2 left-1/2 h-32 w-56 -translate-x-1/2 -translate-y-1/2 rounded-full blur-3xl'
        style={{
          background:
            'radial-gradient(circle, color-mix(in oklch, var(--info) 22%, transparent) 0%, color-mix(in oklch, var(--primary) 10%, transparent) 55%, transparent 100%)',
        }}
      />

      <svg
        viewBox='0 0 380 190'
        fill='none'
        xmlns='http://www.w3.org/2000/svg'
        className='relative h-full w-full overflow-visible'
      >
        <defs>
          <linearGradient
            id='farewell-portal-sky'
            x1='190'
            y1='28'
            x2='190'
            y2='158'
            gradientUnits='userSpaceOnUse'
          >
            <stop offset='0%' stopColor='var(--info)' stopOpacity='0.88' />
            <stop offset='56%' stopColor='var(--primary)' stopOpacity='0.34' />
            <stop offset='100%' stopColor='var(--card)' stopOpacity='0.96' />
          </linearGradient>

          <linearGradient
            id='farewell-door-leaf'
            x1='144'
            y1='34'
            x2='202'
            y2='162'
            gradientUnits='userSpaceOnUse'
          >
            <stop offset='0%' stopColor='var(--card)' />
            <stop offset='100%' stopColor='var(--muted)' />
          </linearGradient>

          <linearGradient
            id='farewell-horizon'
            x1='60'
            y1='158'
            x2='320'
            y2='158'
            gradientUnits='userSpaceOnUse'
          >
            <stop offset='0%' stopColor='var(--border)' stopOpacity='0' />
            <stop offset='25%' stopColor='var(--border)' stopOpacity='0.9' />
            <stop offset='75%' stopColor='var(--border)' stopOpacity='0.9' />
            <stop offset='100%' stopColor='var(--border)' stopOpacity='0' />
          </linearGradient>

          <linearGradient
            id='farewell-trail'
            x1='212'
            y1='116'
            x2='322'
            y2='34'
            gradientUnits='userSpaceOnUse'
          >
            <stop offset='0%' stopColor='var(--info)' stopOpacity='0.25' />
            <stop offset='100%' stopColor='var(--info)' stopOpacity='0.85' />
          </linearGradient>

          <clipPath id='farewell-arch-clip'>
            <path d='M148 158V80C148 56.804 166.804 38 190 38C213.196 38 232 56.804 232 80V158H148Z' />
          </clipPath>
        </defs>

        {/* Architectural geometric backdrop rings */}
        <circle
          cx='190'
          cy='108'
          r='76'
          stroke='var(--border)'
          strokeOpacity='0.55'
          strokeWidth='1'
          strokeDasharray='3 5'
        />
        <circle
          cx='190'
          cy='108'
          r='56'
          stroke='var(--border)'
          strokeOpacity='0.45'
          strokeWidth='1'
        />

        {/* Ground threshold line and soft shadow */}
        <ellipse
          cx='190'
          cy='160'
          rx='72'
          ry='8'
          fill='var(--foreground)'
          fillOpacity='0.06'
        />
        <line
          x1='58'
          y1='158'
          x2='322'
          y2='158'
          stroke='url(#farewell-horizon)'
          strokeWidth='1'
        />

        {/* Outer arched portal frame */}
        <path
          d='M140 158V80C140 52.3858 162.386 30 190 30C217.614 30 240 52.3858 240 80V158H140Z'
          fill='var(--card)'
          stroke='var(--border)'
          strokeWidth='1.25'
        />

        {/* Inner parallel-world sky clipped to arch */}
        <g clipPath='url(#farewell-arch-clip)'>
          <rect
            x='148'
            y='38'
            width='84'
            height='120'
            fill='url(#farewell-portal-sky)'
          />
          {/* Soft clouds inside the portal */}
          <ellipse
            cx='172'
            cy='108'
            rx='28'
            ry='10'
            fill='#ffffff'
            fillOpacity='0.42'
          />
          <ellipse
            cx='212'
            cy='124'
            rx='32'
            ry='11'
            fill='#ffffff'
            fillOpacity='0.34'
          />
          {/* Luminous sun/moon orb */}
          <circle cx='208' cy='68' r='11' fill='#ffffff' fillOpacity='0.26' />
          <circle cx='208' cy='68' r='5.5' fill='#ffffff' fillOpacity='0.88' />
          {/* Fine stars inside the sky */}
          <circle cx='174' cy='64' r='1.4' fill='#ffffff' fillOpacity='0.9' />
          <circle cx='188' cy='52' r='1.1' fill='#ffffff' fillOpacity='0.82' />
          <circle cx='218' cy='88' r='1.2' fill='#ffffff' fillOpacity='0.82' />
        </g>

        {/* Inner arch rim */}
        <path
          d='M148 158V80C148 56.804 166.804 38 190 38C213.196 38 232 56.804 232 80V158'
          stroke='var(--border)'
          strokeOpacity='0.85'
          strokeWidth='1'
        />

        {/* Opened perspective door leaf */}
        <path
          d='M148 158V80C148 59 162 43 182 39L201 47C192 54 188 66 188 80V165L148 158Z'
          fill='url(#farewell-door-leaf)'
          stroke='var(--border)'
          strokeWidth='1.25'
          strokeLinejoin='round'
        />
        {/* Recessed architectural door panels */}
        <path
          d='M156 106V80C156 67 164 56 176 53L181 56C178 63 177 70 177 80V110L156 106Z'
          stroke='var(--border)'
          strokeOpacity='0.8'
          strokeWidth='1'
          fill='var(--background)'
          fillOpacity='0.28'
        />
        <path
          d='M156 116L177 120V152L156 148V116Z'
          stroke='var(--border)'
          strokeOpacity='0.8'
          strokeWidth='1'
          fill='var(--background)'
          fillOpacity='0.2'
        />
        {/* Warm doorknob */}
        <circle cx='182' cy='116' r='2.6' fill='var(--warning)' />
        <circle
          cx='182'
          cy='116'
          r='5'
          fill='var(--warning)'
          fillOpacity='0.22'
        />

        {/* Dotted flight path rising from the open portal */}
        <path
          d='M214 114C236 92 256 122 272 90C282 70 256 64 260 84C264 108 294 64 316 42'
          stroke='url(#farewell-trail)'
          strokeWidth='1.75'
          strokeDasharray='5 6'
          strokeLinecap='round'
        />

        {/* Gently floating origami paper plane */}
        <g className='farewell-float'>
          <path
            d='M308 38L340 24L324 58L318 45L308 38Z'
            fill='var(--card)'
            stroke='var(--info)'
            strokeWidth='1.4'
            strokeLinejoin='round'
          />
          <path
            d='M318 45L340 24'
            stroke='var(--info)'
            strokeOpacity='0.8'
            strokeWidth='1.2'
          />
          <path
            d='M318 45L320 53L325 48'
            stroke='var(--info)'
            strokeOpacity='0.6'
            strokeWidth='1.1'
            strokeLinejoin='round'
          />
        </g>

        {/* Crisp four-point star accents with high contrast in both light & dark */}
        <g className='farewell-twinkle'>
          <path
            d='M104 62L106.2 67.8L112 70L106.2 72.2L104 78L101.8 72.2L96 70L101.8 67.8L104 62Z'
            fill='var(--info)'
            fillOpacity='0.75'
          />
        </g>
        <g className='farewell-twinkle' style={{ animationDelay: '1.4s' }}>
          <path
            d='M268 128L269.6 132.4L274 134L269.6 135.6L268 140L266.4 135.6L262 134L266.4 132.4L268 128Z'
            fill='var(--primary)'
            fillOpacity='0.65'
          />
        </g>
        <circle
          cx='124'
          cy='44'
          r='2'
          fill='var(--primary)'
          fillOpacity='0.45'
        />
        <circle
          cx='254'
          cy='46'
          r='1.75'
          fill='var(--info)'
          fillOpacity='0.6'
        />
      </svg>
    </div>
  )
}

export function FarewellHome() {
  const { t } = useTranslation()
  const user = useAuthStore((state) => state.auth.user)
  const isAuthenticated = !!user

  return (
    <main className='bg-background text-foreground relative flex min-h-svh flex-col overflow-hidden'>
      {/* Architectural grid pattern matching site interior aesthetic */}
      <div
        aria-hidden='true'
        className='pointer-events-none absolute inset-0 bg-[linear-gradient(to_right,var(--border)_1px,transparent_1px),linear-gradient(to_bottom,var(--border)_1px,transparent_1px)] [mask-image:radial-gradient(ellipse_75%_55%_at_50%_18%,black_15%,transparent_80%)] bg-[size:48px_48px] opacity-[0.38] dark:opacity-[0.24]'
      />

      {/* Restrained semantic top & bottom ambient glow */}
      <div
        aria-hidden='true'
        className='pointer-events-none absolute inset-0'
        style={{
          background: [
            'radial-gradient(ellipse 65% 42% at 50% 0%, color-mix(in oklch, var(--info) 11%, transparent) 0%, transparent 70%)',
            'radial-gradient(ellipse 50% 35% at 82% 8%, color-mix(in oklch, var(--primary) 8%, transparent) 0%, transparent 72%)',
            'radial-gradient(ellipse 60% 30% at 50% 100%, color-mix(in oklch, var(--primary) 7%, transparent) 0%, transparent 75%)',
          ].join(', '),
        }}
      />

      {/* Site-native minimal top bar */}
      <header className='border-border/50 bg-background/70 relative z-20 w-full border-b backdrop-blur-xl'>
        <div className='mx-auto flex h-14 max-w-5xl items-center justify-between gap-3 px-4 sm:px-6'>
          <div className='flex min-w-0 items-center gap-2.5'>
            <SystemBrand variant='inline' />
            <span
              aria-hidden='true'
              className='bg-border hidden h-4 w-px sm:inline-block'
            />
            <span className='border-border/70 bg-muted/50 text-muted-foreground hidden items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] font-medium sm:inline-flex'>
              <span className='relative flex size-1.5'>
                <span className='bg-warning absolute inline-flex size-full animate-ping rounded-full opacity-70' />
                <span className='bg-warning relative inline-flex size-1.5 rounded-full' />
              </span>
              <span className='truncate'>{t('Final Banquet Notice')}</span>
            </span>
          </div>

          <div className='flex shrink-0 items-center gap-1 sm:gap-1.5'>
            <LanguageSwitcher />
            <ThemeSwitch />
            <span aria-hidden='true' className='bg-border/70 mx-1 h-4 w-px' />
            {isAuthenticated ? (
              <ProfileDropdown />
            ) : (
              <Button
                size='sm'
                variant='outline'
                className='h-8 rounded-lg px-3 text-xs font-medium'
                render={<Link to='/sign-in' />}
              >
                {t('Sign in')}
              </Button>
            )}
          </div>
        </div>
      </header>

      {/* Main centered content */}
      <div className='relative z-10 mx-auto flex w-full max-w-4xl flex-1 flex-col items-center justify-center px-4 py-10 sm:px-6 sm:py-14'>
        {/* Mobile-only compact status pill */}
        <div className='border-border/70 bg-card/80 text-muted-foreground landing-animate-fade-up mb-4 inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-[11px] font-medium shadow-2xs backdrop-blur-md sm:hidden'>
          <span className='relative flex size-1.5'>
            <span className='bg-warning absolute inline-flex size-full animate-ping rounded-full opacity-70' />
            <span className='bg-warning relative inline-flex size-1.5 rounded-full' />
          </span>
          <span>{t('Final Banquet Notice')}</span>
        </div>

        {/* Architectural DreamDoor centerpiece */}
        <div
          className='landing-animate-scale-in w-full'
          style={{ animationDelay: '40ms' }}
        >
          <DreamDoor />
        </div>

        {/* Title & subtitle */}
        <div className='mt-2 text-center'>
          <h1
            className='landing-animate-fade-up text-[clamp(2.25rem,6vw,3.85rem)] leading-[1.15] font-bold tracking-tight opacity-0'
            style={{ animationDelay: '100ms' }}
          >
            <span>{t('Sorry we ran away prefix')}</span>
            <span className={themeHighlightText}>
              {t('ran away highlight')}
            </span>
            <span>{t('We ran away suffix')}</span>
          </h1>

          <p
            className='landing-animate-fade-up text-muted-foreground mt-3.5 flex items-center justify-center gap-3.5 text-[clamp(1rem,2.2vw,1.35rem)] font-medium tracking-[0.06em] opacity-0'
            style={{ animationDelay: '160ms' }}
          >
            <span
              aria-hidden='true'
              className='to-border h-px w-8 bg-linear-to-r from-transparent sm:w-12'
            />
            <span className='text-foreground/85'>
              {t('No feast lasts forever')}
            </span>
            <span
              aria-hidden='true'
              className='from-border h-px w-8 bg-linear-to-r to-transparent sm:w-12'
            />
          </p>
        </div>

        {/* Structured farewell statement card — mirrors interior dashboard card & bento grid */}
        <Card
          className='border-border/80 bg-card/85 ring-foreground/[0.05] landing-animate-fade-up mt-9 w-full gap-0 overflow-hidden rounded-xl border py-0 text-left opacity-0 shadow-[0_1px_2px_rgba(0,0,0,0.03),0_18px_48px_-24px_color-mix(in_oklch,var(--foreground)_14%,transparent)] ring-1 backdrop-blur-xl'
          style={{ animationDelay: '220ms' }}
        >
          {/* Card header bar */}
          <div className='border-border/60 bg-muted/30 flex flex-wrap items-center justify-between gap-3 border-b px-5 py-4 sm:px-7'>
            <div className='flex min-w-0 items-center gap-3'>
              <div className='border-border/80 bg-background/90 text-primary flex size-8 shrink-0 items-center justify-center rounded-lg border shadow-2xs'>
                <Hourglass className='size-4' strokeWidth={1.75} />
              </div>
              <h2 className='text-card-foreground text-base font-semibold tracking-tight sm:text-lg'>
                {t('This grand feast has reached its final moment')}
              </h2>
            </div>
            <span className='border-border/70 bg-background/70 text-muted-foreground rounded-md border px-2 py-0.5 font-mono text-[11px] font-medium tracking-wider uppercase'>
              LAST CALL
            </span>
          </div>

          {/* Narrative body */}
          <div className='space-y-2 px-5 py-5 text-sm leading-7 sm:px-7 sm:py-6 sm:text-[15px]'>
            {farewellSentenceKeys.map((key, idx) => (
              <p
                key={key}
                className={cn(
                  idx === farewellSentenceKeys.length - 1
                    ? 'text-foreground/95 pt-1 font-medium'
                    : 'text-muted-foreground'
                )}
              >
                {t(key)}
              </p>
            ))}
          </div>

          {/* 3-pillar divided bento row — consistent with LogStatCards & Features */}
          <div className='border-border/60 divide-border/60 grid divide-y border-t md:grid-cols-3 md:divide-x md:divide-y-0'>
            {banquetItems.map((item) => {
              const Icon = item.icon
              return (
                <div
                  key={item.titleKey}
                  className='hover:bg-muted/35 flex flex-col px-5 py-5 transition-colors duration-200 sm:px-6'
                >
                  <div className='flex items-center justify-between gap-2'>
                    <div
                      className={cn(
                        'flex size-9 shrink-0 items-center justify-center rounded-lg border shadow-2xs',
                        item.badgeClassName
                      )}
                    >
                      <Icon
                        className={cn('size-4', item.iconClassName)}
                        strokeWidth={1.75}
                      />
                    </div>
                    <span className='text-muted-foreground/50 font-mono text-[11px] font-medium tabular-nums'>
                      {item.index}
                    </span>
                  </div>
                  <h3 className='text-card-foreground mt-3.5 text-sm font-semibold tracking-tight'>
                    {t(item.titleKey)}
                  </h3>
                  <p className='text-muted-foreground mt-1.5 text-xs leading-relaxed sm:text-[13px]'>
                    {t(item.descriptionKey)}
                  </p>
                </div>
              )
            })}
          </div>
        </Card>

        {/* Quiet editorial quote block */}
        <blockquote
          className='border-border/60 bg-muted/25 text-muted-foreground landing-animate-fade-up mt-7 flex w-full max-w-2xl items-center justify-center gap-4 rounded-xl border px-5 py-4 text-center text-sm leading-7 opacity-0 backdrop-blur-xs sm:px-7 sm:py-5 sm:text-[15px]'
          style={{ animationDelay: '280ms' }}
        >
          <span
            aria-hidden='true'
            className='text-primary/35 hidden shrink-0 font-serif text-3xl leading-none select-none sm:inline'
          >
            “
          </span>
          <span className='flex flex-col gap-0.5'>
            {quoteSentenceKeys.map((key, idx) => (
              <span
                key={key}
                className={cn(
                  idx === quoteSentenceKeys.length - 1 &&
                    'text-foreground/90 font-medium'
                )}
              >
                {t(key)}
              </span>
            ))}
          </span>
          <span
            aria-hidden='true'
            className='text-primary/35 hidden shrink-0 font-serif text-3xl leading-none select-none sm:inline'
          >
            ”
          </span>
        </blockquote>

        {/* Action row — Alipay brand CTA */}
        <div
          className='landing-animate-fade-up mt-7 flex flex-wrap items-center justify-center gap-3 opacity-0'
          style={{ animationDelay: '340ms' }}
        >
          <Button
            size='lg'
            className='group h-11 min-w-48 rounded-lg border-transparent bg-[#1677FF] px-6 text-sm font-medium text-white shadow-[0_10px_24px_-8px_rgba(22,119,255,0.55)] transition-all hover:bg-[#0958D9] hover:shadow-[0_12px_28px_-6px_rgba(22,119,255,0.65)] focus-visible:ring-[#1677FF]/40 [a]:hover:bg-[#0958D9]'
            render={
              <Link to='/dashboard/$section' params={{ section: 'overview' }} />
            }
          >
            <SiAlipay className='size-[1.125rem]' aria-hidden='true' />
            <span>{t('Pay the hefty bill')}</span>
            <ArrowRight className='size-4 transition-transform duration-200 group-hover:translate-x-0.5' />
          </Button>
        </div>
      </div>

      {/* Site-consistent footer */}
      <footer className='border-border/40 text-muted-foreground/75 relative z-10 border-t px-4 py-4 text-center text-xs sm:text-[13px]'>
        <div className='mx-auto flex max-w-5xl flex-wrap items-center justify-center gap-x-2 gap-y-1'>
          <span>
            © 2026 {t('No feast lasts forever')} · {t('The table is cleared')} ·{' '}
            {t("Don't forget the bill")}
          </span>
          <span aria-hidden='true' className='text-muted-foreground/35'>
            ·
          </span>
          <a
            href='https://github.com/QuantumNous/new-api'
            target='_blank'
            rel='noopener noreferrer'
            className='text-foreground/75 hover:text-foreground font-medium transition-colors'
          >
            {t('New API')}
          </a>
        </div>
      </footer>
    </main>
  )
}
