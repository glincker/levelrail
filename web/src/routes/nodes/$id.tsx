import { lazy, Suspense } from 'react'
import { createFileRoute, Link, useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { formatAge } from '../../lib/format'
import {
  fleetResourceUsageQueryOptions,
  useFleetResourceUsage,
} from '../../queries/fleetResourceUsage'
import {
  builtInHostUsage,
  LOCAL_NODE_ID,
} from '../../components/nodes/localNodeRow'
import { LocalHostPage } from '../../components/nodes/LocalHostPage'
import {
  nodeDetailQueryOptions,
  nodeHealthQueryOptions,
  nodeListQueryOptions,
  useNode,
  useNodeHealth,
  useSetNodeWorkloads,
} from '../../queries/nodes'
import { AppUsageCard } from '../../components/serverUsage/AppUsageCard'
import { DiskMap } from '../../components/serverUsage/DiskMap'
import { ConditionsPanel } from '../../components/ConditionsPanel'
import { NodeDetailHeader } from '../../components/nodes/NodeDetailHeader'
import { NodeStatusCard } from '../../components/nodes/NodeStatusCard'
import { NodeAgentCard } from '../../components/NodeAgentCard'
import { NodePlatformCard } from '../../components/nodes/NodePlatformCard'
import { NodeNeverConnectedAlert } from '../../components/NodeNeverConnected'
import { NodeOfflineHelp } from '../../components/nodes/NodeOfflineHelp'
import { NodeAlertStatusCard } from '../../components/NodeAlertStatusCard'
import { HostIoCharts } from '../../components/nodes/HostIoCharts'
import { KernelEvents } from '../../components/nodes/KernelEvents'
import { DiskHealth } from '../../components/nodes/DiskHealth'
import { PoolCard } from '../../components/nodes/PoolCard'
import { RemoteNodeLimits } from '../../components/nodes/RemoteNodeLimits'
import { AddDiskCard } from '../../components/platform/AddDiskCard'
import { ServerProfile } from '../../components/nodes/ServerProfile'
import { PatchSafetyToggle } from '../../components/platform/PatchSafetyToggle'
import { RuntimeUpdateCard } from '../../components/platform/RuntimeUpdateCard'
import { TransferCard } from '../../components/costs/TransferCard'
import { ThreatCard } from '../../components/security/ThreatCard'
import { ServerAccounts } from '../../components/security/ServerAccounts'
import { NodeGpuMetrics } from '../../components/NodeGpuMetrics'
import { NodeCapacityCard } from '../../components/nodes/NodeCapacityCard'
import { NodeThresholdsCard } from '../../components/nodes/NodeThresholdsCard'
import { NodeCapacityForecastCard } from '../../components/NodeCapacityForecastCard'
import { NodeGpuCard } from '../../components/NodeGpuCard'
import { GpuSetupCard } from '../../components/platform/GpuSetupCard'
import { GrowDiskCard } from '../../components/platform/GrowDiskCard'
import { PatchWindowCard } from '../../components/platform/PatchWindowCard'
import { NodeDrainsCard } from '../../components/NodeDrainsCard'
import { NodeSSHHostKeyBanner } from '../../components/NodeSSHHostKeyBanner'
import { NodeLabelsCard } from '../../components/NodeLabelsCard'
import { NodeTaintsCard } from '../../components/NodeTaintsCard'
import { NodeRegionCard } from '../../components/nodes/NodeRegionCard'
import { NodeAllocationCard } from '../../components/nodes/NodeAllocationCard'
import { NodeMetricsDashboard } from '../../components/NodeMetricsDashboard'
import { NodeCpuCard } from '../../components/cpu/NodeCpuCard'
import { NodePatchStatusCard } from '../../components/NodePatchStatusCard'
import { AssetRecordCard } from '../../components/assetRecords/AssetRecordCard'
import { IacExportButton } from '../../components/IacExportButton'
import { IacImportPreview } from '../../components/IacImportPreview'
import { NodeEventsCard } from '../../components/NodeEventsCard'
import { NodeHealthTimelineCard } from '../../components/nodes/NodeHealthTimelineCard'
import { NodeDoctorCard } from '../../components/nodes/NodeDoctorCard'
import { BmcCard } from '../../components/nodes/BmcCard'
import { NodeMaintenanceCard } from '../../components/nodes/NodeMaintenanceCard'
import { NodeMaintenanceNotice } from '../../components/nodes/NodeMaintenanceNotice'
import { ServerSectionLinks } from '../../components/nodes/ServerSectionLinks'
import { serverSectionId } from '../../components/nodes/serverSections'
import { NodeSSHGuardCard } from '../../components/nodes/NodeSSHGuardCard'
import { routeErrorMessage } from '../../lib/apiError'
import { parseMetricsSearch } from '../../lib/observabilitySearch'
import type { TimeRangeKey } from '../../lib/timeRange'
import { Button } from '@/components/ui/button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { InfoTip } from '../../components/kit/InfoTip'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDateTime } from '@/lib/formatDate'

const NodeBaselineCard = lazy(
  () => import('../../components/nodes/NodeBaselineCard'),
)
const ServerLossCard = lazy(() =>
  import('../../components/ServerLossCard').then((m) => ({
    default: m.ServerLossCard,
  })),
)
const NodeFailureCard = lazy(() =>
  import('../../components/NodeFailureCard').then((m) => ({
    default: m.NodeFailureCard,
  })),
)

const NodeMeshCard = lazy(() =>
  import('../../components/NodeMeshCard').then((m) => ({
    default: m.NodeMeshCard,
  })),
)

const CpuAlertsCard = lazy(() =>
  import('../../components/cpu/CpuAlertsCard').then((m) => ({
    default: m.CpuAlertsCard,
  })),
)

const NodeResourcesTab = lazy(
  () => import('../../components/nodes/NodeResourcesTab'),
)

const NodeBuilderTrustCard = lazy(
  () => import('../../components/nodes/NodeBuilderTrustCard'),
)

// Loader primes the node, its health and the node list (the drain dialog's target picker needs it).
export const Route = createFileRoute('/nodes/$id')({
  loader: async ({ context: { queryClient }, params: { id } }) => {
    // The built-in host has no node record to prime.
    if (id === LOCAL_NODE_ID) {
      const usage = await queryClient
        .ensureQueryData(fleetResourceUsageQueryOptions())
        .catch(() => null)
      if (builtInHostUsage(usage?.nodes ?? [])) return
    }
    await Promise.all([
      queryClient.ensureQueryData(nodeDetailQueryOptions(id)),
      queryClient.ensureQueryData(nodeHealthQueryOptions(id)),
      queryClient.ensureQueryData(nodeListQueryOptions()),
    ])
  },
  validateSearch: (
    search: Record<string, unknown>,
  ): { reenroll?: boolean; range?: TimeRangeKey } => {
    const { range } = parseMetricsSearch({ range: search.range })
    const reenroll =
      search.reenroll === true ||
      search.reenroll === 'true' ||
      search.reenroll === 1 ||
      search.reenroll === '1'
    return {
      ...(reenroll ? { reenroll: true } : {}),
      ...(range && range !== 'custom' ? { range } : {}),
    }
  },
  component: NodeDetailPage,
  pendingComponent: NodeDetailSkeleton,
  errorComponent: NodeDetailError,
})

function formatNodeDate(iso: string | undefined, never: string): string {
  return iso ? formatDateTime(new Date(iso)) : never
}

function NodeDetailPage() {
  const { id } = Route.useParams()
  const usage = useFleetResourceUsage()
  const host =
    id === LOCAL_NODE_ID ? builtInHostUsage(usage.data?.nodes ?? []) : undefined
  return host ? <LocalHostPage usage={host} /> : <RecordedNodePage />
}

function RecordedNodePage() {
  const { t } = useTranslation('nodes')
  const { id } = Route.useParams()
  const { reenroll, range } = Route.useSearch()
  const navigate = Route.useNavigate()
  const { data: node } = useNode(id)
  const { data: conditions } = useNodeHealth(id)
  const setWorkloads = useSetNodeWorkloads()

  return (
    <NodeDetailHeader node={node}>
      <NodeMaintenanceNotice nodeId={id} />
      <NodeStatusCard node={node} />
      <ServerSectionLinks />
      <AppUsageCard nodeId={id} />
      {node.is_local ? <DiskMap /> : null}

      <Card>
        <CardHeader className="flex flex-row items-center justify-between gap-2">
          <CardTitle>{t('detail.overview.title')}</CardTitle>
          <div className="flex items-center gap-2">
            <IacExportButton kind="node" name={node.name} />
            <IacImportPreview name={node.name} />
          </div>
        </CardHeader>
        <CardContent>
          <dl className="grid grid-cols-2 gap-4 sm:grid-cols-3">
            <div>
              <dt className="text-xs text-muted-foreground uppercase">
                {t('detail.overview.address')}
              </dt>
              <dd className="mt-1 break-all font-mono text-sm text-foreground">
                {node.address ?? t('detail.overview.notSet')}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground uppercase">
                {t('detail.overview.joined')}
              </dt>
              <dd className="mt-1 text-sm text-foreground">
                {formatNodeDate(node.joined_at, t('detail.overview.never'))}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground uppercase">
                {t('detail.overview.lastSeen')}
              </dt>
              <dd
                className="mt-1 text-sm text-foreground"
                title={formatNodeDate(
                  node.last_seen_at,
                  t('detail.overview.never'),
                )}
              >
                {formatAge(node.last_seen_at, t('detail.overview.never'))}
              </dd>
            </div>
          </dl>
        </CardContent>
      </Card>

      <NodeRegionCard key={node.id} node={node} />

      <NodeAgentCard node={node} openReenroll={reenroll === true} />

      <Card>
        <CardHeader>
          <CardTitle>{t('detail.workloads.title')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <Field orientation="horizontal">
            <Switch
              id="node-accepts-app-workloads"
              checked={node.accepts_app_workloads}
              disabled={setWorkloads.isPending}
              onCheckedChange={(checked) => {
                setWorkloads.mutate(
                  {
                    id: node.id,
                    acceptsAppWorkloads: checked,
                    acceptsBuildWorkloads: node.accepts_build_workloads,
                  },
                  {
                    onSuccess: () => {
                      toast.add({
                        title: checked
                          ? t('detail.workloads.appsOn')
                          : t('detail.workloads.appsOff'),
                        type: 'success',
                      })
                    },
                  },
                )
              }}
            />
            <FieldLabel htmlFor="node-accepts-app-workloads">
              {t('detail.workloads.apps')}
            </FieldLabel>
          </Field>
          <FieldDescription>{t('detail.workloads.appsHint')}</FieldDescription>

          <Field orientation="horizontal">
            <Switch
              id="node-accepts-build-workloads"
              checked={node.accepts_build_workloads}
              disabled={setWorkloads.isPending}
              onCheckedChange={(checked) => {
                setWorkloads.mutate(
                  {
                    id: node.id,
                    acceptsAppWorkloads: node.accepts_app_workloads,
                    acceptsBuildWorkloads: checked,
                  },
                  {
                    onSuccess: () => {
                      toast.add({
                        title: checked
                          ? t('detail.workloads.buildsOn')
                          : t('detail.workloads.buildsOff'),
                        type: 'success',
                      })
                    },
                  },
                )
              }}
            />
            <FieldLabel
              htmlFor="node-accepts-build-workloads"
              className="flex items-center gap-1.5"
            >
              {t('detail.workloads.builds')}
              <InfoTip label={t('detail.workloads.buildsTipLabel')}>
                {t('detail.workloads.buildsTip')}
              </InfoTip>
            </FieldLabel>
          </Field>
          <FieldDescription>
            {t('detail.workloads.buildsHint')}
          </FieldDescription>

          {setWorkloads.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{setWorkloads.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </CardContent>
      </Card>

      <NodeNeverConnectedAlert node={node} />
      <NodeOfflineHelp node={node} />
      <NodePlatformCard node={node} />
      <AssetRecordCard kind="server" id={id} />
      <NodeAlertStatusCard nodeId={id} />

      <Suspense fallback={<Skeleton className="h-24 w-full" />}>
        <NodeBuilderTrustCard nodeId={id} />
        <NodeResourcesTab nodeId={id} />
      </Suspense>

      <NodeGpuCard gpu={node.gpu} />

      <Suspense fallback={<Skeleton className="h-32 w-full" />}>
        <NodeMeshCard nodeId={id} nodeName={node.name} />
      </Suspense>

      <div id={serverSectionId('placement')}>
        <NodeAllocationCard nodeId={id} />
      </div>
      <NodeLabelsCard nodeId={id} />
      <NodeTaintsCard nodeId={id} />
      <div id={serverSectionId('drains')}>
        <NodeDrainsCard nodeId={id} />
      </div>
      <div id={serverSectionId('maintenance')}>
        <NodeMaintenanceCard nodeId={id} />
      </div>
      <NodeSSHGuardCard nodeId={id} />
      <NodeSSHHostKeyBanner nodeId={id} />
      <Suspense fallback={null}>
        <NodeBaselineCard nodeId={id} />
      </Suspense>
      <Suspense fallback={<Skeleton className="h-24 w-full" />}>
        <NodeFailureCard nodeId={id} />
      </Suspense>
      <Suspense fallback={<Skeleton className="h-24 w-full" />}>
        <ServerLossCard nodeId={id} />
      </Suspense>

      <div id={serverSectionId('updates')}>
        <NodePatchStatusCard
          nodeId={id}
          nodeName={node.name}
          isLocal={node.is_local}
        />
        <PatchWindowCard nodeId={id} />
        {node.is_local ? <GrowDiskCard nodeId={id} /> : null}
        {node.is_local ? <GpuSetupCard nodeId={id} /> : null}
        <PatchSafetyToggle nodeId={id} />
        {node.is_local ? <RuntimeUpdateCard nodeId={id} /> : null}
      </div>
      <div id={serverSectionId('history')}>
        <NodeHealthTimelineCard nodeId={id} />
      </div>
      <NodeEventsCard nodeId={id} />
      <NodeDoctorCard nodeId={id} />
      <BmcCard nodeId={id} />
      <NodeCapacityCard nodeId={id} />
      <NodeThresholdsCard nodeId={id} />
      <NodeCapacityForecastCard nodeId={id} />

      <NodeCpuCard nodeId={id} />
      {node.is_local ? null : <RemoteNodeLimits />}
      <ThreatCard nodeId={id} />
      <ServerAccounts nodeId={id} />
      <HostIoCharts nodeId={id} />
      <NodeGpuMetrics nodeId={id} />
      <KernelEvents nodeId={id} />
      <DiskHealth nodeId={id} />
      <PoolCard nodeId={id} />
      <AddDiskCard nodeId={id} />
      <ServerProfile nodeId={id} />
      <TransferCard nodeId={id} />
      <Suspense fallback={<Skeleton className="h-32 w-full" />}>
        <CpuAlertsCard />
      </Suspense>

      <div id={serverSectionId('metrics')}>
        <NodeMetricsDashboard
          nodeId={id}
          rangeKey={range}
          onRangeChange={(next) => {
            void navigate({
              search: (prev) => ({ ...prev, range: next }),
              replace: true,
              resetScroll: false,
            })
          }}
        />
      </div>

      <ConditionsPanel conditions={conditions} />
    </NodeDetailHeader>
  )
}

function NodeDetailSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <div>
        <Skeleton className="h-3 w-14" />
        <div className="mt-1 flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <Skeleton className="h-6 w-36" />
            <Skeleton className="h-5 w-16 rounded-full" />
          </div>
          <div className="flex items-center gap-2">
            <Skeleton className="h-9 w-20 rounded-md" />
            <Skeleton className="h-9 w-20 rounded-md" />
          </div>
        </div>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>
            <Skeleton className="h-4 w-20" />
          </CardTitle>
        </CardHeader>
        <CardContent>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3">
            {Array.from({ length: 3 }, (_, i) => (
              <div key={i} className="space-y-1">
                <Skeleton className="h-3 w-16" />
                <Skeleton className="h-4 w-24" />
              </div>
            ))}
          </div>
        </CardContent>
      </Card>

      {Array.from({ length: 8 }, (_, i) => (
        <Card key={i}>
          <CardHeader>
            <CardTitle>
              <Skeleton className="h-4 w-28" />
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-2/3" />
          </CardContent>
        </Card>
      ))}
    </div>
  )
}

function NodeDetailError({ error }: { error: unknown }) {
  const { t } = useTranslation('nodes')
  const router = useRouter()
  return (
    <Alert variant="destructive">
      <AlertDescription className="space-y-3">
        <p>{routeErrorMessage(error)}</p>
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            onClick={() => {
              void router.invalidate()
            }}
          >
            {t('detail.retry')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            render={<Link to="/nodes" />}
            nativeButton={false}
          >
            {t('detail.back')}
          </Button>
        </div>
      </AlertDescription>
    </Alert>
  )
}
