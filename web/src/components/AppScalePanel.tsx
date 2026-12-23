import { useQuery } from '@tanstack/react-query'
import { useIsDemo } from '../hooks/useDemo'
import { DemoSampleScale } from './demo/DemoSampleResults'
import { FieldLabel } from '@/components/ui/typography'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { InfoTip } from '@/components/kit'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { AppReplicaStepper } from './AppReplicaStepper'
import { PlacementLabel } from './PlacementLabel'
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

// Read-only "after you deploy" view: live numbers only, no sizing tables.
export function AppScalePanel({ app }: { app: AppDetail }) {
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
          <Stat label={t('replicas')} value={String(app.replicas)} />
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

        {placed && servers.size === 1 ? (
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
          {upstreams.length === 0 ? (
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
