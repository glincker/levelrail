import { Link } from '@tanstack/react-router'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { STANDALONE_SCOPE } from '../../lib/standaloneDomain'
import { useUnusedReport } from '../../queries/unusedReport'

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

// Compact list of stopped apps, unreferenced secret names and dead domains. Nothing here deletes.
export function UnusedReportPanel() {
  const { t } = useTranslation('cleanup')
  const report = useUnusedReport()

  if (report.isPending) return <Skeleton className="h-24 w-full" />
  if (report.error || report.data.total === 0) return null
  const { apps, secrets, routes, idle_days } = report.data

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('unused.title')}</CardTitle>
        <p className="text-sm text-muted-foreground">{t('unused.noDelete')}</p>
      </CardHeader>
      <CardContent className="space-y-1 text-sm">
        {apps.map((a) => (
          <div key={`app-${a.name}`} className="flex justify-between gap-3">
            <Link
              to="/apps/$name"
              params={{ name: a.name }}
              className="font-medium hover:underline"
            >
              {a.name}
            </Link>
            <span className="text-muted-foreground">
              {t('unused.stopped', { count: a.idle_days, days: idle_days })}
            </span>
          </div>
        ))}
        {secrets.map((s) => (
          <div
            key={`secret-${s.kind}-${s.owner ?? ''}-${s.name}`}
            className="flex justify-between gap-3"
          >
            <span className="font-medium">
              {s.owner ? `${s.owner}/${s.name}` : s.name}
            </span>
            <span className="text-muted-foreground">
              {reasonLabel(t, s.reason)}
            </span>
          </div>
        ))}
        {routes.map((r) => (
          <div
            key={`route-${r.domain}-${r.app ?? ''}`}
            className="flex justify-between gap-3"
          >
            <Link
              to="/domains/$domain"
              params={{ domain: r.domain }}
              search={{ app: r.app ?? STANDALONE_SCOPE }}
              className="font-medium hover:underline"
            >
              {r.domain}
            </Link>
            <span className="text-muted-foreground">
              {reasonLabel(t, r.reason)}
            </span>
          </div>
        ))}
      </CardContent>
    </Card>
  )
}

// ref: a2e108935f94
