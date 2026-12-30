import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Display } from '@/components/ui/typography'
import { formatDateTime } from '@/lib/formatDate'
import {
  useAppIncidentTimeline,
  type TimelineEntry,
} from '../../queries/appIncidentTimeline'
import { LoadError } from '../LoadError'
import { useDiagnosisShown } from '../overview/useDiagnosisShown'

const WINDOWS = ['1h', '6h', '24h', '7d'] as const
const WIDEST = '7d'

// A deploy cause opens the deploys; any other cause opens the diagnosis card,
// only while the overview actually shows one.
function CauseAction({
  appName,
  cause,
}: {
  appName: string
  cause: TimelineEntry
}) {
  const { t } = useTranslation('alertSetup')
  const diagnosisShown = useDiagnosisShown(appName)
  const deploy = cause.source === 'deploy'
  if (!deploy && !diagnosisShown) return null
  return (
    <Button
      size="sm"
      variant="outline"
      render={
        <Link
          to={deploy ? '/apps/$name/deploys' : '/apps/$name/overview'}
          params={{ name: appName }}
        />
      }
    >
      {t(
        deploy
          ? 'incidentTimeline.viewDeploys'
          : 'incidentTimeline.openDiagnosis',
      )}
    </Button>
  )
}

// One sorted view of alerts, deploys, events and node changes, to read what changed first.
export function AppIncidentTimeline({ appName }: { appName: string }) {
  const { t } = useTranslation('alertSetup')
  const [from, setFrom] = useState<(typeof WINDOWS)[number]>('6h')
  const { data, isPending, isError, error, refetch } = useAppIncidentTimeline(
    appName,
    from,
  )

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Display as="h2" size="section">
          {t('incidentTimeline.title')}
        </Display>
        <div
          className="flex gap-1"
          role="group"
          aria-label={t('incidentTimeline.window')}
        >
          {WINDOWS.map((w) => (
            <Button
              key={w}
              size="sm"
              variant={from === w ? 'secondary' : 'ghost'}
              aria-pressed={from === w}
              onClick={() => setFrom(w)}
            >
              {w}
            </Button>
          ))}
        </div>
      </div>
      {isPending ? (
        <p className="text-sm text-muted-foreground">
          {t('incidentTimeline.loading')}
        </p>
      ) : isError ? (
        <LoadError error={error} onRetry={() => void refetch()} />
      ) : data.entries.length === 0 ? (
        <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
          <span>{t('incidentTimeline.empty')}</span>
          {from === WIDEST ? null : (
            <Button size="sm" variant="outline" onClick={() => setFrom(WIDEST)}>
              {t('incidentTimeline.widen', { window: WIDEST })}
            </Button>
          )}
        </div>
      ) : (
        <>
          {data.probable_cause ? (
            <div className="flex flex-wrap items-center gap-3 text-sm">
              <p>
                {t('incidentTimeline.probable')}{' '}
                <span className="font-medium">{data.probable_cause.title}</span>
              </p>
              <CauseAction appName={appName} cause={data.probable_cause} />
            </div>
          ) : null}
          <ol className="space-y-1 text-sm">
            {data.entries.map((e) => (
              <li
                key={`${e.at}-${e.source}-${e.title}`}
                className="flex flex-wrap gap-x-3"
              >
                <time
                  dateTime={e.at}
                  className="font-mono text-xs text-muted-foreground"
                >
                  {formatDateTime(e.at)}
                </time>
                <span className="w-14 text-xs uppercase text-muted-foreground">
                  {e.source}
                </span>
                <span>{e.title}</span>
                {e.detail ? (
                  <span className="break-all text-muted-foreground">
                    {e.detail}
                  </span>
                ) : null}
              </li>
            ))}
          </ol>
        </>
      )}
    </section>
  )
}
