import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Switch } from '@/components/ui/switch'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast } from '@/components/ui/toast'
import { RelativeTime } from './kit/RelativeTime'
import { PlacementLabel } from './PlacementLabel'
import { RestartInstanceButton } from './RestartInstanceButton'
import { replicaIndexOf, useAppContainers } from '../queries/appContainers'
import { useNodeListOptional } from '../queries/nodes'
import {
  useAppLoadBalancer,
  useAppLoadBalancerStatus,
  type UpstreamState,
} from '../queries/appLoadBalancer'
import {
  useSetUpstreamAdminState,
  type LiveUpstream,
} from '../queries/loadBalancerLive'

const STATE_VARIANT: Record<
  UpstreamState,
  'success' | 'destructive' | 'muted'
> = {
  healthy: 'success',
  unhealthy: 'destructive',
  draining: 'muted',
  disabled: 'muted',
  unknown: 'muted',
}

// Reads the load balancer status the Scale panel already polls; renders
// nothing until a load balancer is configured and has upstreams.
export function AppReplicaTable({ appName }: { appName: string }) {
  const { t: tc } = useTranslation('common')
  const { t } = useTranslation('resources', { keyPrefix: 'replicaTable' })
  const { t: ta } = useTranslation('appReplicas')
  const { t: tr } = useTranslation('appContainers', { keyPrefix: 'restart' })
  const nodes = useNodeListOptional().data
  const containers = useAppContainers(appName).data
  const lb = useAppLoadBalancer(appName)
  const configured = lb.data?.configured === true
  const status = useAppLoadBalancerStatus(appName, configured)
  const setState = useSetUpstreamAdminState(appName)
  const upstreams: LiveUpstream[] | undefined = configured
    ? status.data?.upstreams
    : undefined
  if (!upstreams || upstreams.length === 0) return null

  // Two releases can share a slot during a rollout, so only an unambiguous match gets the action.
  function instanceAt(replica: number) {
    const found = (containers ?? []).filter(
      (c) => c.state === 'running' && replicaIndexOf(c.name) === replica,
    )
    return found.length === 1 ? found[0] : undefined
  }

  function toggle(u: LiveUpstream, drain: boolean) {
    setState.mutate(
      { id: u.id, admin_state: drain ? 'draining' : 'active' },
      {
        onError: (err) => {
          toast.add({
            title: t('drainFailed'),
            description: err.message,
            type: 'error',
          })
        },
      },
    )
  }

  const columns: ResponsiveColumn<LiveUpstream>[] = [
    {
      id: 'replica',
      header: t('replica'),
      primary: true,
      cell: (u) => t('replicaRow', { n: u.replica + 1 }),
    },
    {
      id: 'server',
      header: ta('server'),
      cell: (u) => (
        <PlacementLabel
          nodeId={u.node_id}
          // Without a node list (scoped token) show the id, not "Unassigned".
          nodeName={nodes?.length ? undefined : u.node_id}
          nodes={nodes}
        />
      ),
    },
    {
      id: 'address',
      header: t('address'),
      cell: (u) => <span className="font-mono text-xs">{u.dial}</span>,
    },
    {
      id: 'health',
      header: t('health'),
      cell: (u) => (
        <Badge variant={STATE_VARIANT[u.state]}>{t(`state.${u.state}`)}</Badge>
      ),
    },
    {
      id: 'connections',
      header: t('connections'),
      align: 'end',
      cell: (u) => u.active_connections,
    },
    {
      id: 'weight',
      header: t('weight'),
      align: 'end',
      cell: (u) => u.weight,
    },
    {
      id: 'lastCheck',
      header: t('lastCheck'),
      cell: (u) =>
        u.last_check ? <RelativeTime at={u.last_check} /> : t('never'),
    },
    {
      id: 'drain',
      header: t('drain'),
      cell: (u) => (
        <Switch
          checked={u.admin_state === 'draining' || u.state === 'draining'}
          disabled={setState.isPending || u.state === 'disabled'}
          aria-label={t('drainReplica', { n: u.replica + 1 })}
          onCheckedChange={(next) => {
            toggle(u, next)
          }}
        />
      ),
    },
    {
      id: 'action',
      header: <span className="sr-only">{tr('action')}</span>,
      cardLabel: tr('action'),
      cell: (u) => {
        const instance = instanceAt(u.replica)
        return instance ? (
          <RestartInstanceButton
            appName={appName}
            containerId={instance.id}
            containerName={instance.name}
          />
        ) : null
      },
    },
  ]

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent>
        <ResponsiveTable
          rows={upstreams}
          columns={columns}
          getRowId={(u) => u.id}
          ariaLabel={tc('a11y.tables.appReplicas')}
          horizontalScroll
          flush
        />
      </CardContent>
    </Card>
  )
}
