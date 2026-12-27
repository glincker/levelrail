import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ClockGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { buildWindowCron, parseWindowCron } from '@/lib/autoUpdateWindow'
import { zoneDisplayName } from '@/lib/timezoneOptions'
import { browserTimezone } from '@/lib/userPreferences'
import { isUntouchedZone, isUtcZone, localClock } from '@/lib/zoneTime'
import {
  policyInput,
  policyQueryOptions,
  useSetPolicy,
  type UpgradePolicy,
} from '@/queries/upgradeSchedule'

function Offer({ policy, zone }: { policy: UpgradePolicy; zone: string }) {
  const { t } = useTranslation('onboarding')
  const save = useSetPolicy()
  const parts = parseWindowCron(policy.window_cron)
  return (
    <div className="mx-(--glinr-card-pad) mt-3 flex flex-wrap items-center gap-3 rounded-2xl bg-foreground/4 px-4 py-3">
      <ClockGlassIcon
        aria-hidden="true"
        className="size-7 shrink-0 text-brand"
      />
      <p className="min-w-0 flex-1 basis-48 text-sm">
        {save.error ? (
          <span role="alert" className="text-destructive">
            {save.error.message}
          </span>
        ) : (
          t('zone.offer', {
            zone: zoneDisplayName(zone),
            time: localClock(parts.hour, parts.minute),
          })
        )}
      </p>
      <Button
        type="button"
        size="sm"
        disabled={save.isPending}
        onClick={() =>
          save.mutate(
            policyInput(policy, {
              timezone: zone,
              window_cron: buildWindowCron(parts, policy.window_cron),
            }),
          )
        }
      >
        {t('zone.use', { zone: zoneDisplayName(zone) })}
      </Button>
    </div>
  )
}

/** ZoneSuggestion offers the browser's zone while the server still runs the untouched UTC window. */
export function ZoneSuggestion() {
  const { data } = useQuery(policyQueryOptions())
  const zone = browserTimezone()
  if (!data || isUtcZone(zone) || !isUntouchedZone(data)) return null
  return <Offer policy={data} zone={zone} />
}

// ref: 3121f27122e4
