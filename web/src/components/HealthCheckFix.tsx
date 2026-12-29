import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { appDetailQueryOptions, useUpdateApp } from '../queries/apps'
import { useProbeAttempts } from '../queries/probeAttempts'
import { useRedeployApp } from '../hooks/useRedeployApp'
import type { AppDetail, ServiceProbe } from '../types/appDetail'
import {
  failedHealthProbe,
  healthWithoutPath,
  healthWithPath,
} from '../lib/healthCheckFix'
import { Button } from '@/components/ui/button'

function Fixes({
  app,
  path,
  status,
}: {
  app: AppDetail
  path: string
  status: number
}) {
  const { t } = useTranslation('gitBuild')
  const update = useUpdateApp(app.name)
  const redeploy = useRedeployApp(app.name, app.image)
  const busy = update.isPending || redeploy.isPending
  const apply = (health: AppDetail['health']) => {
    update.mutate({ name: app.name, health }, { onSuccess: redeploy.redeploy })
  }
  return (
    <span
      role="group"
      aria-label={t('healthFix.label')}
      className="flex basis-full flex-wrap items-center gap-2 text-xs"
    >
      <span className="text-muted-foreground">
        {t('healthFix.returned', { path, status })}
      </span>
      {path !== '/' ? (
        <Button
          type="button"
          variant="outline"
          size="xs"
          disabled={busy}
          onClick={() => {
            apply(healthWithPath(app.health, path, '/'))
          }}
        >
          {t('healthFix.useRoot')}
        </Button>
      ) : null}
      <Button
        type="button"
        variant="outline"
        size="xs"
        disabled={busy}
        onClick={() => {
          apply(healthWithoutPath(app.health, path))
        }}
      >
        {t('healthFix.turnOff')}
      </Button>
    </span>
  )
}

function Probed({ appName, deployId }: { appName: string; deployId: string }) {
  const { data: app } = useQuery(appDetailQueryOptions(appName))
  const { data: probes } = useProbeAttempts(appName, deployId, false)
  const readiness: ServiceProbe | null | undefined = app?.health?.readiness
  const failed = failedHealthProbe(readiness, probes)
  if (!app || !failed) return null
  return <Fixes app={app} path={failed.path} status={failed.status} />
}

/** HealthCheckFix says what the failed health check got back and applies a fix in one click. */
export function HealthCheckFix({
  code,
  appName,
  deployId,
}: {
  code: string | undefined
  appName: string
  deployId: string
}) {
  if (code !== 'health_check_failed' || !appName || !deployId) return null
  return <Probed appName={appName} deployId={deployId} />
}
