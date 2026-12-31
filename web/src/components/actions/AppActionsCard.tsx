import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useAlertRules } from '../../queries/alerts'
import { auditLogKeys, fetchAuditLog } from '../../queries/auditLog'
import { deploymentKeys, deployLogsPath } from '../../queries/deployments'
import { ApiError, readErrorMessage } from '../../lib/apiError'
import { actorKind, appChanges, deployProgress } from '../../lib/appActions'
import { pollMs, topicPollMs } from '../../lib/pollTier'
import type { Deployment, DeploymentListPage } from '../../types/deployment'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDateTime } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'

const DEPLOYS_SHOWN = 3
const CHANGES_SHOWN = 5
const AUDIT_FETCH = 50

async function fetchRecentDeploys(
  app: string,
  signal?: AbortSignal,
): Promise<Deployment[]> {
  const params = new URLSearchParams({ app, limit: String(DEPLOYS_SHOWN) })
  const res = await fetch(`/api/v1/deployments?${params.toString()}`, {
    signal,
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `list deployments failed: ${res.status}`),
    )
  }
  return ((await res.json()) as DeploymentListPage).items
}

const when = (iso: string) => formatDateTime(new Date(iso))

function DeployLine({ d }: Readonly<{ d: Deployment }>) {
  const { t } = useTranslation('appOverview')
  const progress = deployProgress(d)
  const why = d.reason || d.wait_reason || d.error_summary || d.commit_message
  return (
    <li className="flex flex-wrap items-baseline gap-x-3 gap-y-1 py-2 text-sm">
      <Badge variant={d.status === 'failed' ? 'destructive' : 'outline'}>
        {t(`actions.status.${d.status}`)}
      </Badge>
      <span>
        {d.author
          ? t('actions.triggerBy', { trigger: d.trigger, who: d.author })
          : t('actions.trigger', { trigger: d.trigger })}
      </span>
      <span className="text-xs text-muted-foreground">
        {when(d.started_at)}
      </span>
      {progress ? (
        <span className="text-xs text-muted-foreground tabular-nums">
          {t('actions.progress', {
            done: progress.done,
            total: progress.total,
          })}
          {progress.step ? ` (${progress.step})` : ''}
        </span>
      ) : null}
      <Link {...deployLogsPath(d)} className="ml-auto text-xs underline">
        {t('actions.logs')}
      </Link>
      {why ? (
        <p className="w-full truncate text-xs text-muted-foreground">
          <ClipReveal text={why} />
          {why}
        </p>
      ) : null}
    </li>
  )
}

export function AppActionsCard({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('appOverview')
  const deploys = useQuery({
    queryKey: [...deploymentKeys.all, 'app-actions', appName],
    queryFn: ({ signal }) => fetchRecentDeploys(appName, signal),
    refetchInterval: () => topicPollMs('steady', 'deploys'),
    retry: false,
  })
  const audit = useQuery({
    queryKey: [...auditLogKeys.all, 'app', appName],
    queryFn: ({ signal }) =>
      fetchAuditLog(
        {
          pathUnder: `/api/v1/apps/${appName}`,
          limit: AUDIT_FETCH,
        },
        signal,
      ),
    refetchInterval: pollMs('steady'),
    retry: false,
  })
  const rules = useAlertRules(appName)
  const firing = (rules.data ?? []).filter((r) => r.firing)
  const changes = appChanges(audit.data ?? [], appName).slice(0, CHANGES_SHOWN)

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('actions.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        {firing.length > 0 ? (
          <ul className="space-y-1">
            {firing.map((r) => (
              <li key={r.id} className="flex flex-wrap gap-2 text-sm">
                <Badge variant="destructive">{t('actions.alert')}</Badge>
                <span>{r.name}</span>
                <span className="text-xs text-muted-foreground">
                  {r.firing_since
                    ? t('actions.alertSince', { time: when(r.firing_since) })
                    : t('actions.alertBySystem')}
                </span>
                <Link
                  to="/apps/$name/alerts"
                  params={{ name: appName }}
                  className="ml-auto text-xs underline"
                >
                  {t('actions.viewAlert')}
                </Link>
              </li>
            ))}
          </ul>
        ) : null}
        <div className="grid gap-4 lg:grid-cols-2">
          <section aria-label={t('actions.deploys')} className="min-w-0">
            <h3 className="text-sm font-medium">{t('actions.deploys')}</h3>
            {deploys.isPending ? (
              <Skeleton className="mt-2 h-16 w-full" />
            ) : deploys.isError ? (
              <p role="alert" className="mt-1 text-sm text-destructive">
                {t('actions.deploysError')}
              </p>
            ) : deploys.data.length === 0 ? (
              <p className="mt-1 text-sm text-muted-foreground">
                {t('actions.deploysEmpty')}
              </p>
            ) : (
              <ul className="divide-y divide-border">
                {deploys.data.map((d) => (
                  <DeployLine key={d.id} d={d} />
                ))}
              </ul>
            )}
          </section>
          <section aria-label={t('actions.changes')} className="min-w-0">
            <h3 className="text-sm font-medium">{t('actions.changes')}</h3>
            {audit.isPending ? (
              <Skeleton className="mt-2 h-16 w-full" />
            ) : audit.isError ? (
              <p className="mt-1 text-sm text-muted-foreground">
                {t('actions.changesError')}
              </p>
            ) : changes.length === 0 ? (
              <p className="mt-1 text-sm text-muted-foreground">
                {t('actions.changesEmpty')}
              </p>
            ) : (
              <ul className="divide-y divide-border">
                {changes.map((e) => (
                  <li key={e.id} className="py-2 text-sm">
                    <p className="truncate font-mono text-xs">
                      <ClipReveal text={e.path} />
                      {e.method} {e.path}
                    </p>
                    <p className="text-xs text-muted-foreground">
                      {t(`actions.actor.${actorKind(e)}`, {
                        name: e.agent_name || e.actor_name || e.actor_id,
                      })}
                      {' · '}
                      {when(e.created_at)}
                      {' · '}
                      {t(
                        e.status_code < 400
                          ? 'actions.accepted'
                          : 'actions.rejected',
                        { code: e.status_code },
                      )}
                    </p>
                  </li>
                ))}
              </ul>
            )}
            {audit.data ? (
              <Link to="/settings/audit-log" className="text-xs underline">
                {t('actions.audit')}
              </Link>
            ) : null}
          </section>
        </div>
        <dl className="grid gap-1 text-xs text-muted-foreground">
          {(['restart', 'stop'] as const).map((k) => (
            <div key={k} className="flex flex-wrap gap-x-1">
              <dt className="font-medium text-foreground">
                {t(`actions.effect.${k}`)}
              </dt>
              <dd>{t(`actions.effect.${k}Detail`)}</dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  )
}

// ref: 5653318f5804
