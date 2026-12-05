import { LockGlassIcon } from '@thesvg/ui-react'
import { cn } from '../../lib/utils'

const CELLS = 11

// A fixed pattern with no finder eyes and no input, so nothing can ever be scanned from it.
const DECOY = Array.from({ length: CELLS * CELLS }, (_, i) => i).filter(
  (i) => (i * 7 + Math.floor(i / CELLS) * 5) % 9 < 4,
)

/** Blurred stand-in shown when an address cannot be opened from a phone. */
export function QrPlaceholder({ className }: { className?: string }) {
  return (
    <span
      data-testid="qr-locked"
      className={cn(
        'relative block overflow-hidden rounded-lg border border-border bg-white',
        className,
      )}
      aria-hidden="true"
    >
      <svg
        viewBox="-1 -1 13 13"
        className="block size-full opacity-40 blur-[2px]"
      >
        {DECOY.map((i) => (
          <circle
            key={i}
            cx={(i % CELLS) + 0.5}
            cy={Math.floor(i / CELLS) + 0.5}
            r={0.45}
            className="fill-slate-700"
          />
        ))}
      </svg>
      <span className="absolute inset-0 flex items-center justify-center">
        <span className="rounded-full bg-slate-900 p-1.5 text-white">
          <LockGlassIcon className="size-5" />
        </span>
      </span>
    </span>
  )
}

// ref: a754799c95e1
