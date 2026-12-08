import { useTranslation } from 'react-i18next'
import { MoonGlassIcon, SunGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatSleepDuration } from '../../lib/sleepTimeline'
import { formatWakeMs, wakeEstimate } from '../../lib/sleepState'
import {
  useSleepSuggestion,
  type AppSleep,
  type SleepSavings,
} from '../../queries/appSleep'
import { MetricTile } from '../kit/MetricTile'
import { RelativeTime } from '../kit/RelativeTime'
import { StatusPill } from '../kit/StatusPill'
import { SleepCtaButton } from './SleepCtaButton'
import { SLEEP_STATE_TONE, sleepPageState, sleepSentence } from './sleepSummary'
import { useSleepCta } from './useSleepCta'

// The length of the window the server's savings_7d covers.
const WEEK_SECONDS = 7 * 86400

function SavedTile({
  label,
  savings,
}: Readonly<{ label: string; savings: SleepSavings }>) {
  const { t } = useTranslation('sleepHistory')
  const memory = savings.memory_gib_hours
  const slept = savings.asleep_seconds > 0
  const measured = slept && memory !== null
  const note = !slept
    ? null
    : t('page.tiles.asleepFor', {
        duration: formatSleepDuration(savings.asleep_seconds),
      })
  return (
    <MetricTile
      label={label}
      value={
        measured
          ? memory.toFixed(2)
          : t(slept ? 'page.tiles.unknown' : 'stats.none')
      }
      unit={measured ? t('page.tiles.memoryUnit') : undefined}
      tone="success"
      info={t('page.tiles.savedInfo')}
      note={
        <p className="text-xs text-muted-foreground">
          {note}
          {measured && savings.cpu_core_hours !== null
            ? `, ${t('savings.cpu', { value: savings.cpu_core_hours.toFixed(2) })}`
            : null}
          {measured && savings.measured_seconds < savings.asleep_seconds
            ? `. ${t('savings.partial', { measured: formatSleepDuration(savings.measured_seconds) })}`
            : null}
        </p>
      }
    />
  )
}

function ShareTile({ savings }: Readonly<{ savings: SleepSavings }>) {
  const { t } = useTranslation('sleepHistory')
  const percent = Math.min(
    100,
    Math.round((savings.asleep_seconds / WEEK_SECONDS) * 100),
  )
  return (
    <MetricTile
      label={t('page.tiles.share')}
      value={`${percent}%`}
      info={t('page.tiles.shareInfo')}
      note={
        <svg
          role="img"
          aria-label={t('page.tiles.shareLabel', { percent })}
          viewBox="0 0 100 4"
          preserveAspectRatio="none"
          className="h-2 w-full overflow-hidden rounded-full bg-muted"
        >
          <rect width={percent} height={4} className="fill-primary" />
        </svg>
      }
    />
  )
}

/** AppSleepHero states the sleep state, what it measurably saved and the next action. */
export function AppSleepHero({
  appName,
  sleep,
  onSettings,
}: Readonly<{ appName: string; sleep: AppSleep; onSettings: () => void }>) {
  const { t } = useTranslation('sleepHistory')
  const suggestion = useSleepSuggestion(appName)
  const cta = useSleepCta(appName, sleep, suggestion)
  const state = sleepPageState(sleep)
  const since = sleep.sleeping ? sleep.since : sleep.awake_since
  const wake = wakeEstimate(sleep.wake_timing)
  const Icon = sleep.sleeping ? MoonGlassIcon : SunGlassIcon
  const showFigures = sleep.enabled || sleep.savings_30d.asleep_seconds > 0

  return (
    <section aria-label={t('page.heroLabel')} className="space-y-3">
      <div className="flex flex-wrap items-center gap-4 rounded-2xl border border-border bg-card p-4 sm:p-5">
        <Icon className="size-10 shrink-0" aria-hidden="true" />
        <div className="min-w-0 flex-1 basis-64 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-base font-semibold text-foreground">
              {t(`page.state.${state}`)}
            </h2>
            <span role="status">
              <StatusPill
                tone={SLEEP_STATE_TONE[state]}
                label={t(sleep.enabled ? 'page.on' : 'page.off')}
                size="sm"
              />
            </span>
            {sleep.enabled && since ? (
              <span className="text-xs text-muted-foreground">
                {t(
                  sleep.sleeping ? 'savings.asleepSince' : 'savings.awakeSince',
                )}{' '}
                <RelativeTime at={since} />
              </span>
            ) : null}
          </div>
          <p className="text-sm text-muted-foreground">
            {sleepSentence(t, sleep, suggestion)}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <SleepCtaButton cta={cta} />
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  aria-haspopup="dialog"
                  onClick={onSettings}
                />
              }
            >
              {t('page.settings')}
            </TooltipTrigger>
            <TooltipContent>{t('page.settingsHint')}</TooltipContent>
          </Tooltip>
        </div>
      </div>
      {showFigures ? (
        <div className="grid grid-cols-[repeat(auto-fit,minmax(11rem,1fr))] gap-3">
          <SavedTile label={t('savings.saved7d')} savings={sleep.savings_7d} />
          <SavedTile
            label={t('savings.saved30d')}
            savings={sleep.savings_30d}
          />
          <ShareTile savings={sleep.savings_7d} />
          <MetricTile
            label={t('page.tiles.wake')}
            value={wake ? formatWakeMs(wake.typicalMs) : t('stats.none')}
            info={t('page.tiles.wakeInfo')}
            note={
              wake ? (
                <div className="text-xs text-muted-foreground">
                  {wake.p95Ms !== null ? (
                    <p>
                      {t('page.tiles.p95', {
                        value: formatWakeMs(wake.p95Ms),
                      })}
                    </p>
                  ) : null}
                  <p>
                    {t('page.tiles.samples', {
                      count: sleep.wake_timing.samples,
                    })}
                  </p>
                </div>
              ) : null
            }
          />
        </div>
      ) : null}
    </section>
  )
}

// ref: 58b8ce80a3b5
