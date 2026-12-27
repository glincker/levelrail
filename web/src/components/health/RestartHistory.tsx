import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { appRestartsQueryOptions } from '../../queries/restartHistory'
import { LoadError } from '../LoadError'
import { RelativeTime } from '../kit/RelativeTime'
import { TONE } from '../kit/tone'
import { logWindow } from './logWindow'
import { RaiseMemoryButton } from './RaiseMemoryButton'

/** When the container restarted and why, with the fix for the newest one. */
export function RestartHistory({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('settingsKit')
  const {
    data: restarts,
    isError,
    error,
    refetch,
  } = useQuery(appRestartsQueryOptions(app))
  const latest = restarts?.[0]
  if (isError && !restarts)
    return (
      <LoadError
        title={t('healthPage.history.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  if (!restarts || !latest) return null
  return (
    <section
      aria-labelledby="restart-history"
      className="space-y-2 rounded-lg border bg-card p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="restart-history" className="text-sm font-semibold">
          {t('healthPage.history.title')}
        </h2>
        {latest.oom_killed ? (
          <RaiseMemoryButton app={app}>
            <Link
              to="/apps/$name/resources"
              params={{ name: app }}
              className={buttonVariants({ size: 'sm' })}
            >
              {t('healthPage.action.raiseMemory')}
            </Link>
          </RaiseMemoryButton>
        ) : (
          <Link
            to="/apps/$name/logs"
            params={{ name: app }}
            search={logWindow(latest.at)}
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('healthPage.action.logs')}
          </Link>
        )}
      </div>
      <ul className="max-h-56 divide-y overflow-y-auto">
        {restarts.map((r) => {
          const tone =
            TONE[r.oom_killed ? 'danger' : r.exit_code ? 'warning' : 'neutral']
          return (
            <li
              key={`${r.container}-${r.at}`}
              className="flex flex-wrap items-center justify-between gap-2 py-1.5 text-xs"
            >
              <RelativeTime at={r.at} live />
              <span
                className={cn(
                  'rounded-full border px-2 py-0.5',
                  tone.border,
                  tone.soft,
                  tone.text,
                )}
              >
                {r.oom_killed
                  ? t('healthPage.problems.oom', {
                      code: r.exit_code ?? 137,
                    })
                  : r.exit_code === undefined
                    ? t('healthPage.history.unknown')
                    : t('healthPage.problems.exit', { code: r.exit_code })}
              </span>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

// ref: 1c713ff10834
