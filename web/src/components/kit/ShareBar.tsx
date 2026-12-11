import { Progress } from '@/components/ui/progress'
import { cn } from '@/lib/utils'

const TONE = {
  primary: '',
  ok: '[&_[data-slot=progress-indicator]]:bg-tone-success-solid',
  warn: '[&_[data-slot=progress-indicator]]:bg-tone-warning-solid',
  error: '[&_[data-slot=progress-indicator]]:bg-tone-danger-solid',
}

// A thin proportion bar so rows compare at a glance; value is a share of max.
export function ShareBar({
  value,
  max,
  label,
  tone = 'primary',
  className,
}: Readonly<{
  value: number
  max: number
  label: string
  tone?: keyof typeof TONE
  className?: string
}>) {
  const pct = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0
  return (
    <Progress
      value={pct}
      aria-label={label}
      className={cn(
        'w-full [&_[data-slot=progress-indicator]]:motion-reduce:transition-none',
        TONE[tone],
        className,
      )}
    />
  )
}

// ref: 7b4ba394b51d
