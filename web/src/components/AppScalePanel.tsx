import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useIsDemo } from '../hooks/useDemo'
import { DemoSampleScale } from './demo/DemoSampleResults'
import { FieldLabel } from '@/components/ui/typography'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { InfoTip } from '@/components/kit'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { AppReplicaStepper } from './AppReplicaStepper'
import { LoadError } from './LoadError'
import { PlacementLabel } from './PlacementLabel'
import { ReplicaFitHint } from './ReplicaFitHint'
import { useNodeListOptional } from '../queries/nodes'
import { autoscaleQueryOptions } from '../queries/autoscale'
import {
  useAppLoadBalancer,
  useAppLoadBalancerStatus,
  type UpstreamState,
} from '../queries/appLoadBalancer'
import { useAppMetricsRow } from '../queries/appsMetrics'
import { formatBytes, formatSize } from '../lib/format'
import type { AppDetail } from '../types/appDetail'
import { formatTime } from '@/lib/formatDate'
import { formatCpuPercent } from '../lib/cpuAlerts'
import { useAppContainers } from '../queries/appContainers'
import { currentRunning } from '../queries/currentReplicas'
import { useAppStatus } from '../queries/appStatus'
import { humanizeCondition } from '../lib/conditionCopy'

const STATES: readonly UpstreamState[] = [
  'healthy',
  'unhealthy',
  'draining',
  'disabled',
  'unknown',
]

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <FieldLabel as="dt">{label}</FieldLabel>
      <dd className="mt-0.5 text-sm text-foreground">{value}</dd>
    </div>
  )
}

// Response-only on GET /api/v1/apps/{name} (internal/api/replica_spread.go).
type WithSpread = AppDetail & {
  replica_spread?: { reason: string; fix?: string }
}

// Read-only "after you deploy" view: live numbers only, no sizing tables.
export function AppScalePanel({ app }: { app: WithSpread }) {
  const { t } = useTranslation('resources', { keyPrefix: 'scale' })
  const { t: tc } = useTranslation('common')
  const { t: ta } = useTranslation('appReplicas')
  const nodes = useNodeListOptional().data
  const metrics = useAppMetricsRow(app.name)
  const autoscale = useQuery(autoscaleQueryOptions(app.name))
  const lb = useAppLoadBalancer(app.name)
  const isDemo = useIsDemo()
  const configured = lb.data?.configured === true
  const status = useAppLoadBalancerStatus(app.name, configured)

  const m = metrics.data
  const policy = autoscale.data
  const limit = app.resources?.memory_bytes
  const upstreams = configured ? (status.data?.upstreams ?? []) : []
  // An empty node_id is the control plane's own server.
  const servers = new Set(upstreams.map((u) => u.node_id ?? ''))
  // Per-copy placement needs a load balancer; without it keep the generic notice.
  const placed = upstreams.length > 1
  // Copies spread over servers leave no single server to measure.
  const fitNodeId = servers.size === 1 ? [...servers][0] : app.node_id
  const fitNode =
    servers.size > 1
      ? undefined
      : nodes?.find((n) => (fitNodeId ? n.id === fitNodeId : n.is_local))

  const containers = useAppContainers(app.name).data
  const conditions = useAppStatus(app.name).data?.conditions ?? []
  const running = containers ? currentRunning(containers).length : undefined
  // Memory in use spans every running container, held previous ones included.
  const measured = containers?.filter((c) => c.state === 'running').length
  const needBytes =
    limit ??
    (m?.memory_usage_bytes && measured
      ? Math.ceil(m.memory_usage_bytes / measured)
      : undefined)
  const blocker =
    conditions.find((c) => c.Type === 'Ready' && c.Status !== 'True') ??
    conditions.find((c) => c.Status === 'False')
  // Stopped and sleeping apps have no copies on purpose.
  const short =
    running !== undefined &&
    running < app.replicas &&
    !app.suspended &&
    blocker?.Reason !== 'Suspended'
  const why = blocker
    ? blocker.Message || humanizeCondition(blocker).detail
    : undefined

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center gap-2">
          <CardTitle>{t('title')}</CardTitle>
          <Badge variant="outline">{t('tag')}</Badge>
          <InfoTip>{t('description')}</InfoTip>
        </div>
      </CardHeader>
      <CardContent className="space-y-5">
        <dl className="grid grid-cols-2 gap-4 sm:grid-cols-4">
          <Stat
            label={t('replicas')}
            value={
              running === undefined
                ? String(app.replicas)
                : ta('running', { running, desired: app.replicas })
            }
          />
          <Stat
            label={t('memoryLimit')}
            value={limit ? formatBytes(limit) : t('noLimit')}
          />
          <Stat
            label={t('cpu')}
            value={
              m?.cpu_percent === undefined
                ? t('unknown')
                : formatCpuPercent(m.cpu_percent)
            }
          />
          <Stat
            label={t('memory')}
            value={
              m?.memory_usage_bytes === undefined
                ? t('unknown')
                : formatSize(m.memory_usage_bytes)
            }
          />
        </dl>

        <AppReplicaStepper app={app} autoscaled={Boolean(policy)} />

        {fitNode && needBytes && !policy && !app.suspended ? (
          <ReplicaFitHint
            nodeId={fitNode.id}
            nodeName={fitNode.name}
            needBytes={needBytes}
            fromLimit={Boolean(limit)}
          />
        ) : null}

        {short ? (
          <Alert variant="warning" role="status">
            <AlertDescription>
              {why
                ? ta('short', { running, desired: app.replicas, reason: why })
                : ta('shortNoReason', { running, desired: app.replicas })}
            </AlertDescription>
          </Alert>
        ) : null}

        {app.replica_spread ? (
          <Alert variant="warning" role="status">
            <AlertDescription className="space-y-1">
              <p>{app.replica_spread.reason}</p>
              {app.replica_spread.fix ? <p>{app.replica_spread.fix}</p> : null}
              <Link to="/nodes" className="underline">
                {ta('placementLink')}
              </Link>
            </AlertDescription>
          </Alert>
        ) : placed && servers.size === 1 ? (
          <Alert variant="warning" role="status">
            <AlertDescription>
              {ta('allOnOne', { n: upstreams.length })}
            </AlertDescription>
          </Alert>
        ) : !placed && app.replicas > 1 ? (
          <Alert role="status">
            <AlertDescription>
              {tc('replicaNotice.sameServer', { replicas: app.replicas })}
            </AlertDescription>
          </Alert>
        ) : null}

        {isDemo ? <DemoSampleScale replicas={app.replicas} /> : null}

        <div className="space-y-1">
          <h3 className="text-sm font-medium">{t('autoscale')}</h3>
          <p className="text-sm text-muted-foreground">
            {policy
              ? t('autoscaleOn', {
                  min: policy.min_replicas,
                  max: policy.max_replicas,
                })
              : t('autoscaleOff')}
          </p>
          {policy ? (
            <p className="text-sm text-muted-foreground">
              {policy.evaluated_at
                ? t('lastDecision', {
                    reason: policy.condition.message || policy.condition.reason,
                    at: formatTime(new Date(policy.evaluated_at)),
                  })
                : t('noDecision')}
            </p>
          ) : null}
        </div>

        <div className="space-y-2">
          <h3 className="text-sm font-medium">{t('replicaHealth')}</h3>
          {lb.isError || status.isError ? (
            <LoadError
              title={t('unknown')}
              error={lb.error ?? status.error}
              onRetry={() => {
                void lb.refetch()
                if (configured) void status.refetch()
              }}
            />
          ) : upstreams.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('noReplicaHealth')}
            </p>
          ) : (
            <ul className="divide-y rounded-md border">
              {upstreams.map((u) => (
                <li
                  key={u.id}
                  className="flex items-center justify-between gap-3 px-3 py-2 text-sm"
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <span className="shrink-0">
                      {t('replicaRow', { n: u.replica + 1 })}
                    </span>
                    <PlacementLabel
                      nodeId={u.node_id}
                      nodeName={nodes?.length ? undefined : u.node_id}
                      nodes={nodes}
                    />
                  </span>
                  <Badge variant={u.healthy ? 'success' : 'warning'}>
                    {t(
                      `state.${STATES.includes(u.state) ? u.state : 'unknown'}`,
                    )}
                  </Badge>
                </li>
              ))}
            </ul>
          )}
        </div>

        <div className="space-y-2">
          <h3 className="text-sm font-medium">{t('guide.title')}</h3>
          <ul className="list-disc space-y-1 pl-5 text-sm text-muted-foreground">
            <li>{t('guide.resize')}</li>
            <li>{t('guide.replicas')}</li>
            <li>{t('guide.autoscale')}</li>
            <li>{t('guide.biggerHost')}</li>
          </ul>
        </div>
      </CardContent>
    </Card>
  )
}
