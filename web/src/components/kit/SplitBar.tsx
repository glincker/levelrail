import { cn } from '@/lib/utils'

export interface SplitBarProps {
  /** The full amount; the lighter end of the bar is what can be freed. */
  value: number
  freeable: number
  /** The largest value in the list, so rows compare at a glance. */
  max: number
  label: string
  className?: string
}

const share = (part: number, max: number) =>
  max > 0 ? Math.min(100, Math.max(0, (part / max) * 100)) : 0

/** SplitBar shows an amount and the part of it that can be freed on one shared scale. */
export function SplitBar({
  value,
  freeable,
  max,
  label,
  className,
}: Readonly<SplitBarProps>) {
  const total = share(value, max)
  const free = Math.min(total, share(freeable, max))
  return (
    <svg
      role="img"
      aria-label={label}
      viewBox="0 0 100 8"
      preserveAspectRatio="none"
      className={cn(
        'h-2.5 w-full overflow-hidden rounded-full bg-muted',
        className,
      )}
    >
      <rect
        width={total - free}
        height="8"
        className="fill-tone-accent-solid"
      />
      <rect
        x={total - free}
        width={free}
        height="8"
        className="fill-tone-warning-solid"
      />
    </svg>
  )
}

// ref: 0638d18babbd
