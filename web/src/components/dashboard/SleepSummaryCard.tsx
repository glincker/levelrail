import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { MoonGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'
import { useSleepFleet } from '../../queries/sleepFleet'
import { useAdvisorSummary } from '../../queries/resourceAdvisor'
import { formatSize } from '../../lib/format'
import { formatSleepDuration } from '../../lib/sleepTimeline'
import { FLOATING_CARD } from './cardStyle'

const LINK =
  'text-sm font-medium text-foreground underline-offset-4 hover:underline max-sm:-my-1.5 max-sm:inline-flex max-sm:min-h-8 max-sm:items-center'

/** SleepSummaryCard sums up sleep when idle on the home page; absent while no app has it on. */
export default function SleepSummaryCard() {
  const { t } = useTranslation('dashboard')
  const { data } = useSleepFleet()
  const { data: advice } = useAdvisorSummary()
  if (!data || !(data.enabled > 0)) return null

  const measured = data.apps.filter(
    (a) => a.sleeping && a.measured_memory_bytes !== null,
  ).length
  const partial = measured > 0 && measured < data.sleeping
  const week = data.asleep_seconds_7d ?? 0
  const suggestions = advice?.by_kind.idle_app ?? 0

  return (
    <section
      aria-label={t('sleepCard.title')}
      className={cn(
        'flex flex-wrap items-center gap-x-5 gap-y-2 px-4 py-3 text-sm text-muted-foreground sm:px-5',
        FLOATING_CARD,
      )}
    >
      <h2 className="flex items-center gap-2 font-semibold text-foreground">
        <MoonGlassIcon
          aria-hidden="true"
          className={cn('size-5', TONE.info.text)}
        />
        {t('sleepCard.title')}
      </h2>
      <span className="tabular-nums">
        {t('sleepCard.asleep', {
          sleeping: data.sleeping,
          count: data.enabled,
        })}
      </span>
      {data.reclaimed_bytes > 0 ? (
        <span className="tabular-nums">
          {t('sleepCard.freed', { size: formatSize(data.reclaimed_bytes) })}
          {partial
            ? ` ${t('sleepCard.partial', { measured, total: data.sleeping })}`
            : null}
        </span>
      ) : null}
      {week > 0 ? (
        <span className="tabular-nums">
          {t('sleepCard.week', { duration: formatSleepDuration(week) })}
        </span>
      ) : null}
      <span className="flex flex-wrap gap-x-4 gap-y-1 sm:ml-auto">
        {suggestions > 0 ? (
          <Link to="/resource-advisor" className={LINK}>
            {t('sleepCard.suggestions', { count: suggestions })}
          </Link>
        ) : null}
        {data.sleeping > 0 ? (
          <Link to="/apps" search={{ status: 'asleep' }} className={LINK}>
            {t('sleepCard.view')}
          </Link>
        ) : null}
      </span>
    </section>
  )
}

// ref: 605d63bb31e4
