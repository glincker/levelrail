import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { formatRelativeTime } from '@/lib/relativeTime'
import { useDatabaseHealthFigures } from '../../../queries/databaseFigures'

export function HealthFiguresCard({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('dbOverview')
  const { data, error } = useDatabaseHealthFigures(name)
  if (!data && !error) return null
  const missing = t('figures.missing')
  const percent = (v?: number) =>
    v === undefined
      ? missing
      : t('figures.percent', { value: Math.round(v * 10) / 10 })
  const rows = data
    ? [
        {
          label: t('figures.connections'),
          value:
            data.connections_used === undefined ||
            data.connections_max === undefined
              ? missing
              : t('figures.ofMax', {
                  used: data.connections_used,
                  max: data.connections_max,
                }),
        },
        {
          label: t('figures.cacheHit'),
          value: percent(data.cache_hit_percent),
        },
        {
          label: t('figures.longQueries', {
            seconds: data.long_query_seconds,
          }),
          value: data.long_running_queries ?? missing,
        },
      ]
    : []
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('figures.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-2 text-sm">
        {error ? (
          <p role="alert" className="text-destructive">
            {t('figures.loadFailed', { error: error.message })}
          </p>
        ) : null}
        {data && data.availability !== 'measured' ? (
          <p className="text-muted-foreground">
            {t(`figures.${data.availability}`)}
          </p>
        ) : null}
        {data?.availability === 'measured' ? (
          <>
            <dl className="grid gap-3 sm:grid-cols-3">
              {rows.map((r) => (
                <div key={r.label}>
                  <dt className="text-xs text-muted-foreground">{r.label}</dt>
                  <dd className="font-medium tabular-nums">{r.value}</dd>
                </div>
              ))}
            </dl>
            {data.sampled_at ? (
              <p className="text-xs text-muted-foreground">
                {t('figures.sampled', {
                  when: formatRelativeTime(data.sampled_at),
                })}
              </p>
            ) : null}
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 37e19f65d12d
