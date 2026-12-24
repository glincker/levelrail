import type { TFunction } from 'i18next'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { STANDALONE_SCOPE } from '../../lib/standaloneDomain'
import { useUnusedReport } from '../../queries/unusedReport'

// Compact list of stopped apps, unreferenced secret names and dead domains. Nothing here deletes.
const ROW =
  'flex flex-col gap-0.5 sm:flex-row sm:items-center sm:justify-between sm:gap-3'
// min-h-11 keeps the tap target at 44px; anywhere-wrap stops long names pushing the card wider.
const NAME = 'min-w-0 [overflow-wrap:anywhere] font-medium'
const LINK = `${NAME} flex min-h-11 items-center rounded-sm hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring`
const PLAIN = `${NAME} flex min-h-11 items-center`
const REASON =
  '-mt-2 pb-2 text-muted-foreground sm:m-0 sm:shrink-0 sm:p-0 sm:text-right'

function reasonLabel(t: TFunction<'cleanup'>, reason: string): string {
  switch (reason) {
    case 'app_stopped':
      return t('unused.reason.app_stopped')
    case 'app_deleted':
      return t('unused.reason.app_deleted')
    default:
      return t('unused.reason.no_reference')
  }
}

export function UnusedReportPanel() {
  const { t } = useTranslation('cleanup')
  const report = useUnusedReport()

  if (report.isPending) return <Skeleton className="h-24 w-full" />

  const data = report.data
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('unused.title')}</CardTitle>
        <p className="text-sm text-muted-foreground">{t('unused.noDelete')}</p>
      </CardHeader>
      <CardContent className="text-sm">
        {report.error || !data ? (
          <p role="alert" className="text-destructive">
            {t('unused.error')}{' '}
            <button
              type="button"
              className="rounded-sm font-medium underline underline-offset-4 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              onClick={() => {
                void report.refetch()
              }}
            >
              {t('retry')}
            </button>
          </p>
        ) : data.total === 0 ? (
          <p className="text-muted-foreground">{t('unused.empty')}</p>
        ) : (
          <ul className="divide-y divide-border">
            {data.apps.map((a) => (
              <li key={`app-${a.name}`} className={ROW}>
                <Link
                  to="/apps/$name"
                  params={{ name: a.name }}
                  className={LINK}
                >
                  {a.name}
                </Link>
                <span className={REASON}>
                  {t('unused.stopped', { count: a.idle_days })}
                </span>
              </li>
            ))}
            {data.secrets.map((s) => (
              <li
                key={`secret-${s.kind}-${s.owner ?? ''}-${s.name}`}
                className={ROW}
              >
                <span className={PLAIN}>
                  {s.owner ? `${s.owner}/${s.name}` : s.name}
                </span>
                <span className={REASON}>{reasonLabel(t, s.reason)}</span>
              </li>
            ))}
            {data.routes.map((r) => (
              <li key={`route-${r.domain}-${r.app ?? ''}`} className={ROW}>
                <Link
                  to="/domains/$domain"
                  params={{ domain: r.domain }}
                  search={{ app: r.app ?? STANDALONE_SCOPE }}
                  className={LINK}
                >
                  {r.domain}
                </Link>
                <span className={REASON}>{reasonLabel(t, r.reason)}</span>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}

// ref: a2e108935f94
