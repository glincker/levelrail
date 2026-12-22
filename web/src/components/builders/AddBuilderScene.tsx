import {
  CheckGlassIcon,
  MonitorGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import '@/styles/orbitMotion.css'

// Machine disc to core disc; the pulse is hidden by the orbit motion guard under reduced motion.
export function AddBuilderScene({
  joined,
  label,
}: Readonly<{ joined: boolean; label: string }>) {
  return (
    <div
      role="img"
      aria-label={label}
      className="flex items-center gap-3 rounded-xl bg-muted/40 px-4 py-5"
    >
      <span className="grid size-11 shrink-0 place-items-center rounded-full bg-card shadow-(--glinr-elev-2)">
        <MonitorGlassIcon aria-hidden="true" className="size-5" />
      </span>
      <svg
        aria-hidden="true"
        viewBox="0 0 200 8"
        preserveAspectRatio="none"
        className="h-2 min-w-0 flex-1 overflow-visible"
      >
        <line
          x1="0"
          y1="4"
          x2="200"
          y2="4"
          vectorEffect="non-scaling-stroke"
          strokeLinecap="round"
          className={cn(
            'stroke-2',
            joined
              ? 'stroke-(--glinr-accent-ring)'
              : 'stroke-border [stroke-dasharray:2_6]',
          )}
        />
        {joined ? null : (
          <line
            x1="0"
            y1="4"
            x2="28"
            y2="4"
            vectorEffect="non-scaling-stroke"
            strokeLinecap="round"
            className="orbit-pulse stroke-(--glinr-accent-ring) stroke-3"
          >
            <animateMotion
              dur="2.2s"
              repeatCount="indefinite"
              path="M0 0 L172 0"
            />
          </line>
        )}
      </svg>
      <span className="relative isolate grid size-11 shrink-0 place-items-center">
        <span className="orbit-core-breathe absolute size-12 rounded-full bg-(--glinr-accent-soft) opacity-70 blur-lg" />
        <span className="relative grid size-11 place-items-center rounded-full bg-card shadow-(--glinr-elev-3) ring-1 ring-(--glinr-accent-ring)">
          {joined ? (
            <CheckGlassIcon
              aria-hidden="true"
              className="size-5 text-tone-success"
            />
          ) : (
            <ServerGlassIcon aria-hidden="true" className="size-5" />
          )}
        </span>
      </span>
    </div>
  )
}

// ref: 925cca3e76e4
