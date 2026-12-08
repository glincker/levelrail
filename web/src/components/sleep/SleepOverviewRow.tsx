import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { MoonGlassIcon, SunGlassIcon } from '@thesvg/ui-react'
import { savingsText } from '../../lib/sleepSavings'
import {
  appSleepQueryOptions,
  useSleepSuggestion,
  type AppSleep,
} from '../../queries/appSleep'
import { useIsStaticSite } from '../../queries/staticSites'
import { StatusPill } from '../kit/StatusPill'
import { SleepCtaButton } from './SleepCtaButton'
import { SLEEP_STATE_TONE, sleepPageState, sleepSentence } from './sleepSummary'
import { useSleepCta } from './useSleepCta'

function RowBody({
  appName,
  sleep,
}: Readonly<{ appName: string; sleep: AppSleep }>) {
  const { t } = useTranslation('sleepHistory')
  const suggestion = useSleepSuggestion(appName)
  const cta = useSleepCta(appName, sleep, suggestion)
  const state = sleepPageState(sleep)
  return (
    <>
      <StatusPill
        tone={SLEEP_STATE_TONE[state]}
        label={t(`page.state.${state}`)}
        size="sm"
      />
      <span className="min-w-0 flex-1 basis-56 text-muted-foreground">
        {sleepSentence(t, sleep, suggestion)}
        {sleep.savings_7d.asleep_seconds > 0 ? (
          <span className="block text-foreground">
            {t('savings.saved7d')}: {savingsText(t, sleep.savings_7d)}
          </span>
        ) : null}
      </span>
      {state === 'blocked' ? null : <SleepCtaButton cta={cta} />}
    </>
  )
}

/** SleepOverviewRow keeps sleep on the overview whether it is on or off. */
export function SleepOverviewRow({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('sleepHistory')
  const isStatic = useIsStaticSite(appName)
  const { data } = useQuery({
    ...appSleepQueryOptions(appName),
    staleTime: 15_000,
    retry: false,
  })
  // A static site has no container to stop.
  if (isStatic) return null
  const Icon = data?.sleeping ? MoonGlassIcon : SunGlassIcon
  return (
    <section
      aria-label={t('overview.title')}
      className="flex min-h-12 flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-border bg-card px-4 py-2 text-sm"
    >
      <Icon className="size-5 shrink-0" aria-hidden="true" />
      <span className="font-medium text-foreground">{t('overview.title')}</span>
      {data ? <RowBody appName={appName} sleep={data} /> : null}
      <Link
        to="/apps/$name/sleep"
        params={{ name: appName }}
        className="ml-auto font-medium text-primary hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      >
        {t('page.open')}
      </Link>
    </section>
  )
}

// ref: 76875f622e01
