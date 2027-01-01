import { useTranslation } from 'react-i18next'
import { ClockGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { GlassTile } from '@/components/ui/glass-tile'
import { LoadError } from '../LoadError'
import { formatDateTime } from '@/lib/formatDate'
import { useSinceHealthy } from '../../queries/sinceHealthy'

/** SinceHealthyCard lists what was recorded as changing since the app last worked. */
export function SinceHealthyCard({ appName }: { appName: string }) {
  const { t } = useTranslation('sinceHealthy')
  const { data, isError, error, refetch } = useSinceHealthy(appName)
  if (!data) {
    if (!isError) return null
    return (
      <Card>
        <CardContent>
          <LoadError
            title={t('title')}
            error={error}
            onRetry={() => void refetch()}
          />
        </CardContent>
      </Card>
    )
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2 className="flex items-center gap-2">
            <GlassTile size="sm" tone="muted">
              <ClockGlassIcon />
            </GlassTile>
            {t('title')}
          </h2>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        {data.entries.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : (
          <ol className="max-h-72 space-y-1 overflow-y-auto text-sm">
            {data.entries.map((e, i) => (
              <li
                key={`${e.ref ?? e.kind}-${e.at}-${i}`}
                className="flex flex-wrap items-baseline gap-x-2"
              >
                <time
                  dateTime={e.at}
                  className="text-xs text-muted-foreground tabular-nums"
                >
                  {formatDateTime(e.at)}
                </time>
                <span className="break-all text-foreground">{e.title}</span>
                {e.count && e.count > 1 ? (
                  <span className="text-xs text-muted-foreground">
                    {t('times', { count: e.count })}
                  </span>
                ) : null}
                {e.actor ? (
                  <span className="text-xs text-muted-foreground">
                    {e.actor}
                  </span>
                ) : null}
              </li>
            ))}
          </ol>
        )}
        <p className="text-xs text-muted-foreground">
          {t(`basis.${data.basis}`, { at: formatDateTime(data.since) })}
        </p>
        {data.notes?.map((n) => (
          <p
            key={`${n.source}-${n.state}`}
            className="text-xs text-muted-foreground"
          >
            {t(`note.${n.state}`, {
              source: t(`source.${n.source}`, { defaultValue: n.source }),
            })}
          </p>
        ))}
      </CardContent>
    </Card>
  )
}

// ref: d4d9acb4e12e
