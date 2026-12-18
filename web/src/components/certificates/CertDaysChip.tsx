import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { expiryChipTone, type ExpiryChipTone } from '../../lib/certExpiry'

const TONE_CLASS: Record<ExpiryChipTone, string> = {
  expired: 'border-tone-danger-border bg-tone-danger-soft text-tone-danger',
  critical: 'border-tone-danger-border bg-tone-danger-soft text-tone-danger',
  warn: 'border-tone-warning-border bg-tone-warning-soft text-tone-warning',
  ok: 'border-border text-muted-foreground',
}

/** Days left as a colored chip; the words carry the state, not only the color. */
export function CertDaysChip({
  days,
  warnDays,
}: {
  days: number
  warnDays?: number
}) {
  const { t } = useTranslation('https')
  const tone = expiryChipTone(days, warnDays)
  return (
    <span
      data-tone={tone}
      className={cn(
        'inline-flex h-6 shrink-0 items-center rounded-full border px-2 text-xs font-medium tabular-nums',
        TONE_CLASS[tone],
      )}
    >
      {tone === 'expired'
        ? t('certHub.timeline.health.expired')
        : t('certHub.daysLeft', { count: days })}
    </span>
  )
}

// ref: c39d8976fc2b
