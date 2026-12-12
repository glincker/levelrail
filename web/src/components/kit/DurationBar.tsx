const MIN_PERCENT = 4

// SVG width attributes size the fill without inline styles; the duration
// text beside it is what assistive tech reads, so the bar is hidden.
export function DurationBar({ value, max }: { value: number; max: number }) {
  if (max <= 0 || value < 0) return null
  const percent = Math.min(100, Math.max(MIN_PERCENT, (value / max) * 100))
  return (
    <svg
      aria-hidden="true"
      data-slot="duration-bar"
      className="h-1 w-12 shrink-0 overflow-hidden rounded-full"
    >
      <rect width="100%" height="100%" className="fill-muted" />
      <rect
        width={`${String(Math.round(percent))}%`}
        height="100%"
        className="fill-muted-foreground"
      />
    </svg>
  )
}

// ref: 74032dbdb5fc
