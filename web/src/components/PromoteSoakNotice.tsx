import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Checkbox } from '@/components/ui/checkbox'
import { formatDuration } from '../lib/goDuration'
import type { PromoteSoak } from '../types/promote'

// Minimum healthy time before promotion, with the audited override.
export function PromoteSoakNotice({
  soak,
  override,
  onOverride,
}: {
  soak: PromoteSoak
  override: boolean
  onOverride: (next: boolean) => void
}) {
  const { t, i18n } = useTranslation('environments')
  const duration = (seconds: number) =>
    formatDuration(seconds * 1000, i18n.language)
  const required = duration(soak.required_seconds)
  if (soak.remaining_seconds <= 0) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('promoteSoak.passed', { required })}
      </p>
    )
  }
  return (
    <Alert>
      <AlertDescription className="space-y-2">
        <p>
          {soak.healthy
            ? t('promoteSoak.waiting', {
                healthy: duration(soak.healthy_seconds),
                required,
                remaining: duration(soak.remaining_seconds),
              })
            : t('promoteSoak.unhealthy', { required })}
        </p>
        <label className="flex items-center gap-2 text-sm">
          <Checkbox checked={override} onCheckedChange={onOverride} />
          {t('promoteSoak.override')}
        </label>
      </AlertDescription>
    </Alert>
  )
}

// ref: 45c56ac2fac8
