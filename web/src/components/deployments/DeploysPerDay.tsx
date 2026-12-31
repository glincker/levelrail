import { useTranslation } from 'react-i18next'
import type { DeploymentDay } from '../../types/deployment'

const CHART_HEIGHT = 40

/** Succeeded and failed deploys per UTC day; a click narrows the list to it. */
export function DeploysPerDay({
  days,
  onDay,
}: {
  days: readonly DeploymentDay[]
  onDay: (since: string, until: string) => void
}) {
  const { t, i18n } = useTranslation('deploys')
  // UTC here on purpose: the server buckets by UTC day, not the viewer's zone.
  const dayFormat = new Intl.DateTimeFormat(i18n.language, {
    dateStyle: 'medium',
    timeZone: 'UTC',
  })
  const peak = Math.max(0, ...days.map((d) => d.succeeded + d.failed))
  if (peak === 0) return null
  const height = (n: number) =>
    n === 0 ? 0 : Math.max(2, (n / peak) * CHART_HEIGHT)
  return (
    <div className="space-y-1">
      <p className="text-xs text-muted-foreground">{t('perDay.title')}</p>
      <ul className="flex items-end gap-0.5" aria-label={t('perDay.title')}>
        {days.map((day) => {
          const label = t('perDay.day', {
            date: dayFormat.format(new Date(`${day.date}T00:00:00Z`)),
            succeeded: day.succeeded,
            failed: day.failed,
          })
          const ok = height(day.succeeded)
          const bad = height(day.failed)
          return (
            <li key={day.date} className="min-w-0 flex-1">
              <button
                type="button"
                aria-label={label}
                title={label}
                className="block w-full rounded-sm outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring"
                onClick={() => {
                  const start = Date.parse(`${day.date}T00:00:00Z`)
                  onDay(
                    new Date(start).toISOString(),
                    new Date(start + 86_400_000).toISOString(),
                  )
                }}
              >
                <svg
                  className="w-full"
                  height={CHART_HEIGHT + 2}
                  aria-hidden="true"
                >
                  <rect
                    x="10%"
                    width="80%"
                    y={CHART_HEIGHT - ok}
                    height={ok}
                    className="fill-current text-tone-success"
                  />
                  {/* The gap keeps the two apart without relying on colour. */}
                  <rect
                    x="10%"
                    width="80%"
                    y={CHART_HEIGHT - ok - bad - (ok && bad ? 2 : 0)}
                    height={bad}
                    className="fill-current text-tone-danger"
                  />
                  <rect
                    x="0"
                    width="100%"
                    y={CHART_HEIGHT + 1}
                    height="1"
                    className="fill-current text-border"
                  />
                </svg>
              </button>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

// ref: 1548ac8aecde
