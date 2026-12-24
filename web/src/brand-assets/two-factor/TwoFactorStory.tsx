// Copyright (c) GLINCKER. All rights reserved. See ../LICENSE. Not Apache-2.0.
import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  KeyGlassIcon,
  PauseGlassIcon,
  PlayGlassIcon,
  ShieldAlertGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { BrandIcon } from '@/components/BrandIcon'
import { BrandMarkGlyph } from '@/components/BrandMarkGlyph'
import { useBrand } from '@/hooks/useBrand'
import { usePrefersReducedMotion } from '@/hooks/usePrefersReducedMotion'
import './two-factor.css'

const SLIDES = ['password', 'phone', 'done'] as const
const PHONE_SLIDE = 1
const SLIDE_SECONDS = 6
const WINDOW_SECONDS = 30
// Starts late in the window so the codes refresh while the phone slide is up.
const FIRST_TICK = 21

// Fake codes: decorative only, never derived from a real secret.
const EXAMPLE_CODES = [
  ['605 177', '284 913', '931 402'],
  ['872 044', '517 360', '146 859'],
  ['418 296', '039 725', '760 531'],
] as const

function codesAt(tick: number) {
  return EXAMPLE_CODES[
    Math.floor(tick / WINDOW_SECONDS) % EXAMPLE_CODES.length
  ]!
}

function CountdownRing({
  remaining,
  className,
}: {
  remaining: number
  className?: string
}) {
  return (
    <svg
      viewBox="0 0 24 24"
      className={cn('size-6 shrink-0 -rotate-90', className)}
    >
      <circle
        cx="12"
        cy="12"
        r="9"
        fill="none"
        strokeWidth="3.5"
        className="stroke-current opacity-25"
      />
      <circle
        cx="12"
        cy="12"
        r="9"
        fill="none"
        strokeWidth="3.5"
        strokeLinecap="round"
        pathLength={WINDOW_SECONDS}
        strokeDasharray={WINDOW_SECONDS}
        strokeDashoffset={WINDOW_SECONDS - remaining}
        className="stroke-current transition-[stroke-dashoffset] duration-1000 ease-linear motion-reduce:transition-none"
      />
    </svg>
  )
}

export function AppTile({
  label,
  children,
}: {
  /** Names the mark when no text beside it does. */
  label?: string
  children: ReactNode
}) {
  return (
    <span
      role={label ? 'img' : undefined}
      aria-label={label}
      title={label}
      className="flex size-9 shrink-0 items-center justify-center rounded-xl bg-white p-1.5 text-black shadow-md ring-1 tfs-tile"
    >
      {children}
    </span>
  )
}

function CodeRow({
  logo,
  name,
  code,
  remaining,
  primary = false,
}: {
  logo: ReactNode
  name: string
  code: string
  remaining: number
  primary?: boolean
}) {
  return (
    <div
      className={cn(
        'flex items-center gap-2.5 rounded-2xl px-2.5 py-3 text-left',
        primary ? 'tfs-row-primary text-white' : 'tfs-field',
      )}
    >
      <AppTile>{logo}</AppTile>
      <span className="min-w-0 flex-1">
        <span className="block text-xs leading-tight font-medium opacity-80">
          {name}
        </span>
        <span
          key={code}
          className="block animate-in font-mono text-xl leading-tight font-bold tracking-tight tabular-nums duration-500 fade-in motion-reduce:animate-none"
        >
          {code}
        </span>
      </span>
      <CountdownRing
        remaining={remaining}
        className={primary ? undefined : 'text-brand'}
      />
    </div>
  )
}

function StatusBar() {
  return (
    <div className="flex h-9 items-center justify-between px-5 text-xs font-semibold tabular-nums">
      <span>9:41</span>
      <span className="flex items-center gap-1.5">
        <span className="flex items-end gap-0.5">
          <span className="h-1 w-0.5 rounded-full bg-current" />
          <span className="h-1.5 w-0.5 rounded-full bg-current" />
          <span className="h-2 w-0.5 rounded-full bg-current" />
          <span className="h-2.5 w-0.5 rounded-full bg-current" />
        </span>
        <span className="flex h-2.5 w-5 rounded-sm border border-current p-px">
          <span className="w-3/4 rounded-xs bg-current" />
        </span>
      </span>
    </div>
  )
}

function Phone({ tick }: { tick: number }) {
  const { t } = useTranslation('twoFactorNudge')
  const brand = useBrand()
  const codes = codesAt(tick)
  const remaining = WINDOW_SECONDS - (tick % WINDOW_SECONDS)
  const rim = 'absolute inset-0 tfs-rim'
  return (
    <div className="relative tfs-phone">
      {/* Stacked slabs behind the face read as the side of the device when it tilts. */}
      <div className={cn(rim, 'tfs-rim-back')} />
      <div className={cn(rim, 'tfs-rim-3')} />
      <div className={cn(rim, 'tfs-rim-2')} />
      <div className={cn(rim, 'tfs-rim-1')} />
      <div className="absolute inset-0 tfs-bezel p-0.5">
        <div className="size-full tfs-glass bg-black p-1.5">
          <div className="relative size-full overflow-hidden rounded-3xl tfs-screen">
            <div className="absolute inset-x-0 top-0 h-40 tfs-screen-glow" />
            <div className="relative">
              <StatusBar />
              <span className="absolute top-2 left-1/2 h-5 w-16 -translate-x-1/2 rounded-full bg-black" />
              <div className="px-2.5 pt-2">
                <p className="px-1 pb-2.5 text-left text-lg font-bold tracking-tight">
                  {t('preview.app')}
                </p>
                <div className="space-y-2">
                  <CodeRow
                    primary
                    logo={<BrandMarkGlyph />}
                    name={brand.Name}
                    code={codes[0]}
                    remaining={remaining}
                  />
                  <CodeRow
                    logo={
                      <BrandIcon name="google" onLight className="size-full" />
                    }
                    name={t('preview.account.google')}
                    code={codes[1]}
                    remaining={remaining}
                  />
                  <CodeRow
                    logo={
                      <BrandIcon name="github" onLight className="size-full" />
                    }
                    name={t('preview.account.github')}
                    code={codes[2]}
                    remaining={remaining}
                  />
                </div>
              </div>
            </div>
            <div className="absolute tfs-glare w-32" />
          </div>
        </div>
      </div>
    </div>
  )
}

function SignInMock({ done, code }: { done: boolean; code: string }) {
  const brand = useBrand()
  return (
    <div className="w-64 rounded-3xl p-4 text-left ring-1 tfs-mock">
      <div className="flex items-center gap-2 text-sm font-semibold">
        <span className="size-6">
          <BrandMarkGlyph />
        </span>
        {brand.Name}
      </div>
      <div className="mt-3 flex h-10 items-center gap-2 rounded-xl px-3 tfs-field">
        <KeyGlassIcon className="size-4" />
        <span className="flex flex-1 gap-1">
          {Array.from({ length: 9 }, (_, i) => (
            <span key={i} className="size-1.5 rounded-full bg-current" />
          ))}
        </span>
        <CircleCheckGlassIcon className="size-5 text-success" />
      </div>
      <div className="mt-2 flex items-center gap-1">
        {Array.from(code.replace(' ', ''), (digit, i) => (
          <span
            key={i}
            className={cn(
              'flex h-10 flex-1 items-center justify-center rounded-lg font-mono text-lg font-bold ring-2 ring-inset',
              done ? 'tfs-digit-ok' : 'tfs-digit-off',
            )}
          >
            {done ? digit : null}
          </span>
        ))}
      </div>
    </div>
  )
}

function Badge({
  className,
  children,
}: {
  className: string
  children: ReactNode
}) {
  return (
    <span
      className={cn(
        'absolute flex items-center justify-center text-white tfs-badge',
        className,
      )}
    >
      {children}
    </span>
  )
}

function Scene({
  slide,
  tick,
  still,
  className,
  artClassName,
}: {
  slide: number
  tick: number
  still: boolean
  /** Sets the visible height; the art is drawn 23rem tall and scaled by artClassName. */
  className: string
  artClassName?: string
}) {
  const { t } = useTranslation('twoFactorNudge')
  const glide = still ? undefined : 'tfs-glide'
  return (
    <div
      role="img"
      aria-label={t('preview.label')}
      className={cn('relative overflow-hidden tfs-fade', className)}
    >
      <div className={cn('absolute inset-x-0 top-0 tfs-art', artClassName)}>
        <div className="absolute inset-x-0 top-0 mx-auto h-full rounded-full tfs-halo blur-xl" />
        <div className="absolute inset-0 tfs-stage">
          <div
            className={cn(
              'absolute left-1/2 tfs-tilt',
              glide,
              slide === 0 && 'tfs-tilt-left',
              slide === 1 && 'tfs-tilt-center',
              slide === 2 && 'tfs-tilt-right',
            )}
          >
            <Phone tick={tick} />
          </div>
        </div>
        <div
          className={cn(
            'absolute left-1/2 tfs-signin',
            glide,
            slide === 0 && 'tfs-signin-left',
            slide === 1 && 'tfs-signin-away',
            slide === 2 && 'tfs-signin-right',
          )}
        >
          <SignInMock done={slide === 2} code={codesAt(tick)[0]} />
          <Badge
            className={cn(
              '-top-6 -right-5 size-14 rounded-2xl bg-destructive',
              glide,
              slide !== 0 && 'tfs-badge-away',
            )}
          >
            <ShieldAlertGlassIcon className="size-8" />
          </Badge>
          <Badge
            className={cn(
              'size-24 rounded-3xl tfs-badge-ok',
              glide,
              slide !== 2 && 'tfs-badge-away',
            )}
          >
            <ShieldCheckGlassIcon className="size-16" />
          </Badge>
        </div>
      </div>
    </div>
  )
}

/** The phone slide on its own, still, for the first step of the setup dialog. */
export function TwoFactorPhoneArt({ className }: { className: string }) {
  return (
    <Scene
      slide={PHONE_SLIDE}
      tick={0}
      still
      className={className}
      artClassName="tfs-art-small"
    />
  )
}

/** Three slide story of a two-factor sign-in; children sit between the scene and its captions. Opens on the phone and never moves under reduced motion. */
export function TwoFactorStory({ children }: { children: ReactNode }) {
  const { t } = useTranslation('twoFactorNudge')
  const reduced = usePrefersReducedMotion()
  const [clock, setClock] = useState({
    slide: reduced ? PHONE_SLIDE : 0,
    dwell: 0,
    tick: FIRST_TICK,
  })
  const [paused, setPaused] = useState(false)
  // Keyboard focus on a dot holds the story; the pointer never does, so it keeps looping.
  const [held, setHeld] = useState(false)
  // Bumped by a dot so the timer restarts and the picked slide gets its full time.
  const [picks, setPicks] = useState(0)

  useEffect(() => {
    if (reduced || paused) return undefined
    const id = window.setInterval(
      () =>
        setClock((c) => {
          const tick = c.tick + 1
          if (held) return { ...c, tick }
          if (c.dwell + 1 < SLIDE_SECONDS)
            return { ...c, tick, dwell: c.dwell + 1 }
          return { tick, dwell: 0, slide: (c.slide + 1) % SLIDES.length }
        }),
      1000,
    )
    return () => window.clearInterval(id)
  }, [reduced, paused, held, picks])

  const pauseLabel = paused ? t('slides.play') : t('slides.pause')
  return (
    <div role="group" aria-label={t('slides.label')} className="w-full">
      <Scene
        slide={clock.slide}
        tick={clock.tick}
        still={reduced}
        className="tfs-scene"
        artClassName="tfs-art-fit"
      />
      {children}
      <div className="mx-auto mt-2 grid max-w-sm">
        {SLIDES.map((key, i) => (
          <p
            key={key}
            aria-hidden={i !== clock.slide}
            className={cn(
              'col-start-1 row-start-1 text-base font-medium text-balance transition-opacity duration-500 motion-reduce:transition-none',
              i !== clock.slide && 'opacity-0',
            )}
          >
            {t(`slides.${key}`)}
          </p>
        ))}
      </div>
      <div className="mt-2 flex items-center justify-center">
        <div
          className="flex"
          onKeyUp={() => setHeld(true)}
          onBlur={() => setHeld(false)}
        >
          {SLIDES.map((key, i) => (
            <button
              key={key}
              type="button"
              aria-label={t(`slides.${key}`)}
              aria-current={i === clock.slide ? 'step' : undefined}
              onClick={() => {
                setClock((c) => ({ ...c, slide: i, dwell: 0 }))
                setPicks((n) => n + 1)
              }}
              className="group flex h-8 items-center rounded-full px-1.5 outline-none focus-visible:ring-2 tfs-focus"
            >
              <span
                className={cn(
                  'h-2 rounded-full transition-[width,background-color] duration-300 motion-reduce:transition-none',
                  i === clock.slide ? 'w-6 bg-brand' : 'w-2 tfs-dot',
                )}
              />
            </button>
          ))}
        </div>
        {reduced ? null : (
          <button
            type="button"
            aria-label={pauseLabel}
            title={pauseLabel}
            onClick={() => setPaused(!paused)}
            className="ml-1 flex size-8 items-center justify-center rounded-full text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 tfs-focus"
          >
            {paused ? (
              <PlayGlassIcon className="size-4" />
            ) : (
              <PauseGlassIcon className="size-4" />
            )}
          </button>
        )}
      </div>
    </div>
  )
}
