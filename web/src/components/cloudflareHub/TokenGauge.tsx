import { useTranslation } from 'react-i18next'
import { expiryState, meterSegments, METER_SEGMENTS } from '@/lib/cloudflareHub'
import type { CloudflareCheck } from '../../queries/cloudflareHub'

const TONE = {
  ok: 'bg-tone-success-solid',
  soon: 'bg-tone-warning-solid',
  expired: 'bg-tone-danger-solid',
  none: 'bg-muted-foreground/40',
} as const

// Segmented gauge of the remaining token lifetime; every fifth tick is taller like a scale.
export function TokenGauge({
  check,
  now,
}: Readonly<{ check: CloudflareCheck; now: number }>) {
  const { t } = useTranslation('cloudflareHub')
  const exp = expiryState(check.expires_at, now)
  const known = meterSegments(check.not_before, check.expires_at, now)
  // An unknown start must not read as an empty, loading-looking gauge.
  const filled = known ?? (exp.state === 'expired' ? 0 : METER_SEGMENTS)
  const label =
    exp.state === 'none'
      ? t('noExpiry')
      : exp.state === 'expired'
        ? t('expired')
        : t('expiresIn', { count: exp.daysLeft })
  return (
    <div className="flex min-w-0 items-center gap-3">
      <div
        role="meter"
        aria-label={t('lifetime')}
        aria-valuemin={0}
        aria-valuemax={METER_SEGMENTS}
        aria-valuenow={filled}
        aria-valuetext={label}
        className="flex h-6 w-44 items-end gap-0.5"
      >
        {Array.from({ length: METER_SEGMENTS }, (_, i) => (
          <span
            key={i}
            className={`flex-1 rounded-xs transition-colors duration-150 motion-reduce:transition-none ${i % 4 === 0 ? 'h-6' : 'h-4'} ${i < filled ? TONE[exp.state] : 'bg-muted'}`}
          />
        ))}
      </div>
      <p className="text-xs leading-tight">
        <span className="block text-muted-foreground">{t('lifetime')}</span>
        <span className="font-semibold text-foreground">{label}</span>
      </p>
    </div>
  )
}

// ref: 963cd97d0037
