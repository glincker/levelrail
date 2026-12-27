import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useExternalAppVolumes,
  useExternalApps,
} from '../../queries/externalApps'
import { ageInDays } from '../../lib/format'
import { ExternalAppControls, ExternalStatus } from './ExternalAppControls'

/** Stacks another tool runs, all of them or one project's. With none at all, root is offered a way to find some. */
// Volume backups are a root read, so only root rows ask for them.
function BackupAge({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('liftExternal')
  const query = useExternalAppVolumes(name)
  if (query.isError) {
    return <span className="text-muted-foreground">{t('unknown')}</span>
  }
  const volumes = query.data?.filter((v) => !v.skipped) ?? []
  if (volumes.length === 0) return null
  const newest = volumes
    .flatMap((v) => v.backups)
    .filter((b) => b.status === 'succeeded')
    .map((b) => b.started_at)
    .sort()
    .at(-1)
  const days = ageInDays(newest)
  let label = t('never')
  if (days !== null) {
    label = days === 0 ? t('today') : t('daysAgo', { count: days })
  }
  return (
    <span className="flex items-center gap-2">
      <span className="text-muted-foreground">{label}</span>
      <Button
        variant="outline"
        size="sm"
        aria-label={t('backUpApp', { name })}
        render={<Link to="/external-apps/$name" params={{ name }} />}
        nativeButton={false}
      >
        {t('backUp')}
      </Button>
    </span>
  )
}

export function ExternalAppsCard({
  projectId,
}: Readonly<{ projectId?: string }>) {
  const { t } = useTranslation('externalApps')
  const { t: tf } = useTranslation('externalFind')
  const isRoot = useIsRoot()
  const query = useExternalApps()
  const apps = (query.data ?? []).filter(
    (a) => projectId === undefined || a.project_id === projectId,
  )
  if (apps.length === 0) {
    if (!isRoot || !query.isSuccess || projectId !== undefined) return null
    return (
      <Card className="flex-row flex-wrap items-center justify-between gap-3 p-4">
        <p className="text-sm text-muted-foreground">{tf('hint')}</p>
        <Button
          variant="outline"
          size="sm"
          render={<Link to="/migrate" />}
          nativeButton={false}
        >
          {tf('find')}
        </Button>
      </Card>
    )
  }
  return (
    <Card className="gap-0 py-0">
      <div className="p-4">
        <h2 className="text-base font-semibold">{t('title')}</h2>
        <p className="text-sm text-muted-foreground">{t('hint')}</p>
      </div>
      <ul className="max-h-96 overflow-y-auto border-t border-border">
        {apps.map((app) => (
          <li
            key={app.name}
            className="flex flex-wrap items-center gap-3 border-b border-border px-4 py-3 text-sm last:border-b-0"
          >
            <Link
              to="/external-apps/$name"
              params={{ name: app.name }}
              className="font-medium break-all hover:underline"
            >
              {app.name}
            </Link>
            <ExternalStatus status={app.status} />
            <span className="text-muted-foreground">
              {t('running', {
                running: app.running,
                total: app.containers?.length ?? 0,
              })}
            </span>
            {isRoot ? <BackupAge name={app.name} /> : null}
            <div className="ms-auto">
              <ExternalAppControls app={app} />
            </div>
          </li>
        ))}
      </ul>
    </Card>
  )
}
