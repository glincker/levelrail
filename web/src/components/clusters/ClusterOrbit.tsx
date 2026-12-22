import { useTranslation } from 'react-i18next'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { cn } from '@/lib/utils'
import type { ConnectMode } from './ConnectGuide'
import '@/styles/orbitMotion.css'

interface Rider {
  brand: BrandIconName
  label: string
  mode: ConnectMode
  arm: string
  upright: string
}

interface Ring {
  box: string
  spin: string
  counter: string
  riders: readonly Rider[]
}

// Only the five paths the wizard really offers; k3s and Kubernetes both open Any cluster.
const RINGS: readonly Ring[] = [
  {
    box: 'size-[52%]',
    spin: 'orbit-ring-a',
    counter: 'orbit-counter-a',
    riders: [
      {
        brand: 'k3s',
        label: 'k3s',
        mode: 'kubeconfig',
        arm: 'rotate-[30deg]',
        upright: '-rotate-[30deg]',
      },
      {
        brand: 'kubernetes',
        label: 'Kubernetes',
        mode: 'kubeconfig',
        arm: 'rotate-[210deg]',
        upright: '-rotate-[210deg]',
      },
    ],
  },
  {
    box: 'size-[84%]',
    spin: 'orbit-ring-b',
    counter: 'orbit-counter-b',
    riders: [
      {
        brand: 'amazon-eks',
        label: 'Amazon EKS',
        mode: 'eks',
        arm: 'rotate-[0deg]',
        upright: '-rotate-[0deg]',
      },
      {
        brand: 'google-cloud',
        label: 'Google GKE',
        mode: 'gke',
        arm: 'rotate-[120deg]',
        upright: '-rotate-[120deg]',
      },
      {
        brand: 'azure-aks',
        label: 'Azure AKS',
        mode: 'aks',
        arm: 'rotate-[240deg]',
        upright: '-rotate-[240deg]',
      },
    ],
  },
]

// Compact scene for the empty state: Kubernetes at the core, spin and glow stop under reduced motion.
export function ClusterOrbit({
  onPick,
  className,
}: Readonly<{ onPick: (mode: ConnectMode) => void; className?: string }>) {
  const { t } = useTranslation('clusters')
  return (
    <div
      role="group"
      aria-label={t('empty.sceneLabel')}
      className={cn(
        '@container relative isolate mx-auto aspect-square w-full max-w-72',
        className,
      )}
    >
      <div className="absolute inset-0 grid place-items-center">
        <div
          aria-hidden="true"
          className="orbit-core-breathe absolute size-20 rounded-full bg-(--glinr-accent-soft) opacity-60 blur-xl"
        />
        <div
          aria-hidden="true"
          className="relative z-10 grid size-14 place-items-center rounded-full bg-card shadow-(--glinr-elev-3) ring-1 ring-(--glinr-accent-ring)"
        >
          <BrandIcon name="kubernetes" className="size-8" />
        </div>
      </div>
      {RINGS.map((ring) => (
        <div
          key={ring.box}
          className={cn(
            'group/ring pointer-events-none absolute inset-0 m-auto rounded-full border border-border/40',
            ring.box,
            ring.spin,
          )}
        >
          {ring.riders.map((rider) => (
            <div
              key={rider.brand}
              className={cn('pointer-events-none absolute inset-0', rider.arm)}
            >
              <span className="absolute top-0 left-1/2 -translate-x-1/2 -translate-y-1/2">
                <span className={cn('block', ring.counter)}>
                  <span className={cn('block', rider.upright)}>
                    <button
                      type="button"
                      aria-label={t('empty.riderLabel', { brand: rider.label })}
                      onClick={() => {
                        onPick(rider.mode)
                      }}
                      className="pointer-events-auto grid size-10 place-items-center rounded-full bg-card shadow-(--glinr-elev-2) outline-none hover:shadow-(--glinr-elev-3) focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring) motion-reduce:transition-none"
                    >
                      <BrandIcon name={rider.brand} className="size-5" />
                    </button>
                  </span>
                </span>
              </span>
            </div>
          ))}
        </div>
      ))}
    </div>
  )
}

// ref: 51d21f7cbc9e
