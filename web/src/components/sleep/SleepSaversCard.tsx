import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useSleepSavers } from '../../queries/sleepSavers'

export function SleepSaversCard() {
  const { t } = useTranslation('deploys')
  const { data } = useSleepSavers()
  const savers = data?.top_savers ?? []
  if (savers.length === 0) return null
  return (
    <section className="space-y-1">
      <h4 className="text-xs font-semibold text-muted-foreground">
        {t('appSleep.savers.title')}
      </h4>
      <ul className="divide-y divide-border">
        {savers.map((s) => (
          <li
            key={s.name}
            className="flex flex-wrap items-center gap-x-3 py-1.5 text-xs"
          >
            <Link
              to="/apps/$name/sleep"
              params={{ name: s.name }}
              className="mr-auto break-all text-sm text-foreground hover:underline"
            >
              {s.name}
            </Link>
            <span className="tabular-nums text-muted-foreground">
              {t('appSleep.savers.asleep', {
                hours: (s.asleep_seconds_7d / 3600).toFixed(1),
              })}
            </span>
            <span className="tabular-nums text-muted-foreground">
              {t('appSleep.savers.wakes', { count: s.wake_count_7d })}
            </span>
            <span className="tabular-nums text-muted-foreground">
              {s.memory_gib_hours_saved_7d === undefined
                ? t('appSleep.savers.unknown')
                : t('appSleep.savers.saved', {
                    value: s.memory_gib_hours_saved_7d.toFixed(1),
                  })}
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: f8515d1f169d
