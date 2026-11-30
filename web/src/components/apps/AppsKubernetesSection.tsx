import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { useDeploymentStatus } from '../../queries/clusters'
import type { AppListEntry } from '../../types/appDetail'

// Live status comes from the cluster, the local list reports cluster apps as stopped.
function LiveStatus({
  cluster,
  app,
}: Readonly<{ cluster: string; app: string }>) {
  const { t } = useTranslation('clusters')
  const status = useDeploymentStatus(cluster, app)
  const s = status.data
  if (status.isPending) {
    return <Badge variant="muted">{t('deployment.checking')}</Badge>
  }
  if (status.isError || !s) {
    return <Badge variant="muted">{t('deployment.stale')}</Badge>
  }
  if (!s.found) {
    return <Badge variant="warning">{t('appsSection.notFound')}</Badge>
  }
  return (
    <Badge variant={s.ready ? 'success' : 'warning'}>
      {t('deployment.ready', { ready: s.ready_replicas, total: s.replicas })}
    </Badge>
  )
}

export function AppsKubernetesSection({
  apps,
}: Readonly<{ apps: AppListEntry[] }>) {
  const { t } = useTranslation('clusters')
  if (apps.length === 0) return null
  return (
    <section aria-label={t('appsSection.title')} className="space-y-2">
      <div className="flex items-center justify-between gap-2 border-b border-border pb-1">
        <h2 className="text-sm font-medium">
          {t('appsSection.title')}{' '}
          <span className="text-xs font-normal text-muted-foreground">
            {t('appsSection.count', { count: apps.length })}
          </span>
        </h2>
        <Link
          to="/clusters"
          className="text-xs text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        >
          {t('appsSection.manage')}
        </Link>
      </div>
      <ul className="divide-y divide-border rounded-lg border border-border bg-card">
        {apps.map((app) =>
          app.target ? (
            <li
              key={app.name}
              className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2 text-sm"
            >
              <Link
                to="/apps/$name"
                params={{ name: app.name }}
                className="min-w-0 flex-1 basis-40 truncate font-medium hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              >
                {app.name}
              </Link>
              <Badge variant="outline">{app.target.cluster}</Badge>
              <span className="text-xs text-muted-foreground">
                {app.target.namespace}
              </span>
              <LiveStatus cluster={app.target.cluster} app={app.name} />
            </li>
          ) : null,
        )}
      </ul>
    </section>
  )
}
