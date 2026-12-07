import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { MoonGlassIcon, SunGlassIcon } from '@thesvg/ui-react'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { savingsText } from '../../lib/sleepSavings'
import {
  appSleepQueryOptions,
  useAppSleepActions,
} from '../../queries/appSleep'
import { RelativeTime } from '../kit/RelativeTime'

/** OverviewSleepState is the compact state and off switch, shown only while sleep is on. */
export function OverviewSleepState({ appName }: { appName: string }) {
  const { t } = useTranslation('sleepHistory')
  const { data } = useQuery({
    ...appSleepQueryOptions(appName),
    staleTime: 15_000,
    retry: false,
  })
  const { setIdle } = useAppSleepActions(appName)
  if (!data?.enabled) return null
  const since = data.sleeping ? data.since : data.awake_since
  const Icon = data.sleeping ? MoonGlassIcon : SunGlassIcon
  return (
    <section
      aria-label={t('overview.title')}
      className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl border border-border bg-card px-4 py-2 text-sm"
    >
      <Icon className="size-5" aria-hidden="true" />
      <Link
        to="/apps/$name/deploys"
        params={{ name: appName }}
        className="font-medium text-foreground hover:underline"
      >
        {t('overview.title')}
      </Link>
      <span className="text-muted-foreground">
        {t(data.sleeping ? 'savings.asleepSince' : 'savings.awakeSince')}{' '}
        {since ? <RelativeTime at={since} /> : null}
      </span>
      {data.savings_7d && data.savings_7d.asleep_seconds > 0 ? (
        <span className="min-w-0 text-muted-foreground">
          {t('savings.saved7d')}: {savingsText(t, data.savings_7d)}
        </span>
      ) : null}
      <Switch
        size="sm"
        className="ml-auto"
        checked
        disabled={setIdle.isPending}
        aria-label={t('overview.turnOff')}
        onCheckedChange={() =>
          setIdle.mutate(
            { idle_minutes: 0 },
            {
              onError: (error) =>
                toast.add({
                  title: t('overview.turnOffError'),
                  description: error.message,
                  type: 'error',
                }),
            },
          )
        }
      />
    </section>
  )
}

// ref: 2d01e5ad2693
