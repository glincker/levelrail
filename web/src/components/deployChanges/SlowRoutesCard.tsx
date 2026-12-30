import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/lib/formatDate'
import { useSlowRoutes } from '../../queries/deployChanges'

const ms = (value: number) => formatNumber(Math.round(value))

/** Routes that answer slower since this deploy. */
export function SlowRoutesCard({
  appName,
  deployId,
}: Readonly<{ appName: string; deployId: string }>) {
  const { t } = useTranslation('deployChanges')
  const { data, error } = useSlowRoutes(appName, deployId)
  if (error)
    return (
      <p className="text-xs wrap-anywhere text-muted-foreground">
        {t('slow.title')}: {error.message}
      </p>
    )
  if (!data || data.state === 'none') return null
  const routes = data.routes ?? []
  return (
    <section
      aria-label={t('slow.title')}
      className="space-y-2 rounded-lg border border-border px-3 py-2"
    >
      <h3 className="text-sm font-semibold text-foreground">
        {t('slow.title')}
      </h3>
      {data.state !== 'ok' ? (
        <p className="text-sm text-muted-foreground">
          {t(`slow.state.${data.state}`, { value: data.min_requests })}
        </p>
      ) : (
        <>
          <p className="text-xs text-muted-foreground">
            {t('slow.compared', {
              value: data.compared,
              skipped: data.too_few,
            })}
          </p>
          {routes.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('slow.noneFound')}
            </p>
          ) : (
            <ul className="divide-y divide-border/60">
              {routes.map((r) => (
                <li
                  key={r.route}
                  className="flex flex-wrap items-baseline justify-between gap-x-3 py-1.5 text-sm"
                >
                  <span className="font-mono break-all">{r.route}</span>
                  <span className="text-xs text-muted-foreground tabular-nums">
                    <span className="font-medium text-tone-warning">
                      {t('slow.percent', { value: ms(r.slower_percent) })}
                    </span>{' '}
                    {t('slow.times', {
                      before: ms(r.before_avg_ms),
                      after: ms(r.after_avg_ms),
                    })}{' '}
                    {t('slow.requests', {
                      before: r.before_requests,
                      after: r.after_requests,
                    })}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  )
}

// ref: d77942c5c779
