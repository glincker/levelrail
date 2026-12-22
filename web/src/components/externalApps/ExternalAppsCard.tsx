import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Card } from '@/components/ui/card'
import { useExternalApps } from '../../queries/externalApps'
import { ExternalAppControls, ExternalStatus } from './ExternalAppControls'

/** Stacks another tool runs, all of them or one project's. Renders nothing without any. */
export function ExternalAppsCard({
  projectId,
}: Readonly<{ projectId?: string }>) {
  const { t } = useTranslation('externalApps')
  const apps = (useExternalApps().data ?? []).filter(
    (a) => projectId === undefined || a.project_id === projectId,
  )
  if (apps.length === 0) return null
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
            <div className="ms-auto">
              <ExternalAppControls app={app} />
            </div>
          </li>
        ))}
      </ul>
    </Card>
  )
}
