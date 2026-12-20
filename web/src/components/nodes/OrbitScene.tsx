import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import {
  BrandIcon,
  hasMonoVariant,
  type BrandIconName,
} from '@/components/BrandIcon'
import { cn } from '@/lib/utils'

export type OrbitRiderKind =
  'host' | 'cloud' | 'cluster' | 'network' | 'builder'

interface Rider {
  brand: BrandIconName
  label: string
  kind: OrbitRiderKind
}

type RingKey = 'a' | 'b' | 'c'

interface Ring {
  key: RingKey
  box: string
  spin: string
  counter: string
  riders: Rider[]
  // Static angle classes: arm rotation and its inverse so logos stay upright.
  arms: string[]
  upright: string[]
  lines: boolean
}

const RINGS: Ring[] = [
  {
    key: 'a',
    box: 'size-[36%]',
    spin: 'orbit-ring-a',
    counter: 'orbit-counter-a',
    riders: [
      { brand: 'linux', label: 'Linux', kind: 'host' },
      { brand: 'debian', label: 'Debian', kind: 'host' },
      { brand: 'docker', label: 'Docker', kind: 'host' },
    ],
    arms: ['rotate-[20deg]', 'rotate-[140deg]', 'rotate-[260deg]'],
    upright: ['-rotate-[20deg]', '-rotate-[140deg]', '-rotate-[260deg]'],
    lines: true,
  },
  {
    key: 'b',
    box: 'size-[60%]',
    spin: 'orbit-ring-b',
    counter: 'orbit-counter-b',
    riders: [
      { brand: 'hetzner', label: 'Hetzner', kind: 'cloud' },
      { brand: 'digitalocean', label: 'DigitalOcean', kind: 'cloud' },
      { brand: 'aws', label: 'AWS', kind: 'cloud' },
      { brand: 'google-cloud', label: 'Google Cloud', kind: 'cloud' },
      { brand: 'azure', label: 'Azure', kind: 'cloud' },
      { brand: 'vultr', label: 'Vultr', kind: 'cloud' },
      { brand: 'oracle', label: 'Oracle', kind: 'cloud' },
    ],
    arms: [
      'rotate-[0deg]',
      'rotate-[51deg]',
      'rotate-[103deg]',
      'rotate-[154deg]',
      'rotate-[206deg]',
      'rotate-[257deg]',
      'rotate-[309deg]',
    ],
    upright: [
      '-rotate-[0deg]',
      '-rotate-[51deg]',
      '-rotate-[103deg]',
      '-rotate-[154deg]',
      '-rotate-[206deg]',
      '-rotate-[257deg]',
      '-rotate-[309deg]',
    ],
    lines: false,
  },
  {
    key: 'c',
    box: 'size-[84%]',
    spin: 'orbit-ring-c',
    counter: 'orbit-counter-c',
    riders: [
      { brand: 'kubernetes', label: 'Kubernetes', kind: 'cluster' },
      { brand: 'wireguard', label: 'WireGuard', kind: 'network' },
      { brand: 'apple', label: 'Apple', kind: 'builder' },
    ],
    arms: ['rotate-[60deg]', 'rotate-[180deg]', 'rotate-[300deg]'],
    upright: ['-rotate-[60deg]', '-rotate-[180deg]', '-rotate-[300deg]'],
    lines: false,
  },
]

// Entrance stagger, one static class per rider index.
const ENTER_DELAY = [
  '[animation-delay:0ms]!',
  '[animation-delay:60ms]!',
  '[animation-delay:120ms]!',
  '[animation-delay:180ms]!',
  '[animation-delay:240ms]!',
  '[animation-delay:300ms]!',
  '[animation-delay:360ms]!',
  '[animation-delay:420ms]!',
  '[animation-delay:480ms]!',
  '[animation-delay:540ms]!',
  '[animation-delay:600ms]!',
  '[animation-delay:660ms]!',
  '[animation-delay:720ms]!',
]

interface OrbitSceneProps {
  /** Show the Mac builder rider only when the server offers a macOS command. */
  showMac?: boolean
  /** compact drops the outer ring for a small companion panel. */
  size?: 'full' | 'compact'
  onPick: (kind: OrbitRiderKind, brand: BrandIconName) => void
  className?: string
}

export function OrbitScene({
  onPick,
  className,
  showMac = false,
  size = 'full',
}: OrbitSceneProps) {
  const { t } = useTranslation('nodes')
  let index = 0

  return (
    <div
      role="group"
      aria-label={t('empty.sceneLabel')}
      className={cn(
        '@container relative isolate mx-auto aspect-square w-full max-w-xl [content-visibility:auto]',
        className,
      )}
    >
      <div
        aria-hidden="true"
        className="absolute inset-0 -z-10 overflow-hidden [mask-image:radial-gradient(closest-side,black_45%,transparent_100%)]"
      >
        <div className="orbit-star-drift-1 absolute -inset-20 bg-[radial-gradient(var(--glinr-star)_1px,transparent_1px)] bg-size-[64px_32px]" />
        <div className="orbit-star-drift-2 absolute -inset-20 bg-[radial-gradient(var(--glinr-star)_1px,transparent_1px)] bg-size-[32px_32px] bg-position-[13px_7px] opacity-60" />
        <div className="absolute -top-12 -left-12 size-3/5 rounded-full bg-(--glinr-accent-soft) opacity-70 blur-3xl" />
        <div className="absolute -right-16 -bottom-16 size-1/2 rounded-full bg-(--glinr-glow-teal) opacity-15 blur-3xl" />
      </div>

      <div className="absolute inset-0 grid place-items-center">
        <div
          aria-hidden="true"
          className={cn(
            'orbit-core-breathe absolute size-24 rounded-full bg-(--glinr-accent-soft) opacity-60 blur-xl @md:size-32',
            size === 'compact' && 'size-14 @md:size-14',
          )}
        />
        <div
          aria-hidden="true"
          className={cn(
            'relative z-10 grid size-14 place-items-center rounded-full bg-card shadow-(--glinr-elev-3) ring-1 ring-(--glinr-accent-ring) @md:size-18',
            size === 'compact' && 'size-10 @md:size-10',
          )}
        >
          <ServerGlassIcon className="size-6 @md:size-8" aria-hidden="true" />
        </div>
      </div>

      {RINGS.filter((ring) => size === 'full' || ring.key === 'b').map(
        (ring) => (
          <div
            key={ring.key}
            className={cn(
              'group/ring pointer-events-none absolute inset-0 m-auto rounded-full border border-border/40',
              size === 'compact' ? 'size-[82%]' : ring.box,
              ring.spin,
            )}
          >
            {ring.riders.map((rider, i) => {
              if (rider.kind === 'builder' && !showMac) return null
              const delay = ENTER_DELAY[index++ % ENTER_DELAY.length]
              return (
                <div
                  key={rider.brand}
                  className={cn(
                    'pointer-events-none absolute inset-0',
                    ring.arms[i],
                  )}
                >
                  {ring.lines && (
                    <svg
                      aria-hidden="true"
                      viewBox="0 0 100 100"
                      className="absolute inset-0 size-full overflow-visible"
                    >
                      <path
                        d="M50 0 L50 50"
                        pathLength={1}
                        className="orbit-line-draw fill-none stroke-glinr-accent/40 stroke-[0.4] [stroke-dasharray:1] [stroke-dashoffset:1]"
                      />
                      <circle r="0.9" className="orbit-pulse fill-glinr-accent">
                        <animateMotion
                          dur="3s"
                          begin={`-${i}s`}
                          repeatCount="indefinite"
                          path="M50 2 L50 50"
                        />
                      </circle>
                    </svg>
                  )}
                  <span className="pointer-events-none absolute top-0 left-1/2 -translate-x-1/2 -translate-y-1/2 focus-within:z-20 hover:z-20">
                    <span className={cn('block', ring.counter)}>
                      <span className={cn('block', ring.upright[i])}>
                        <button
                          type="button"
                          aria-label={t('empty.riderLabel', {
                            brand: rider.label,
                          })}
                          onClick={() => onPick(rider.kind, rider.brand)}
                          className={cn(
                            'kit-tile-enter group/rider pointer-events-auto relative grid size-8 place-items-center rounded-full bg-card text-foreground shadow-(--glinr-elev-2) outline-none hover:shadow-(--glinr-elev-3) hover:ring-1 hover:ring-(--glinr-accent-ring) focus-visible:shadow-(--glinr-elev-3) focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring) @sm:size-10',
                            size === 'compact' && 'size-6 @sm:size-6',
                            delay,
                          )}
                        >
                          <BrandIcon
                            name={rider.brand}
                            mono={
                              rider.brand === 'apple' &&
                              hasMonoVariant(rider.brand)
                            }
                            className={cn(
                              'size-4 @sm:size-5',
                              size === 'compact' && 'size-3.5 @sm:size-3.5',
                            )}
                          />
                          <span
                            aria-hidden="true"
                            className="pointer-events-none absolute top-full left-1/2 mt-1.5 -translate-x-1/2 rounded-full bg-popover px-2 py-0.5 text-xs whitespace-nowrap text-popover-foreground opacity-0 shadow-(--glinr-elev-2) transition-opacity group-hover/rider:opacity-100 group-focus-visible/rider:opacity-100 motion-reduce:transition-none"
                          >
                            {t('empty.connect')}
                          </span>
                        </button>
                      </span>
                    </span>
                  </span>
                </div>
              )
            })}
          </div>
        ),
      )}
    </div>
  )
}

// ref: af230c03d43f
