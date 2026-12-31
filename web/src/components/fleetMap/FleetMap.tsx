import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ApiError } from '../../lib/apiError'
import { BETA_FEATURES_PATH, lockedSearch } from '../../lib/experimental'
import { appKeys, fetchApps } from '../../queries/apps'
import { useBackupCoverage } from '../../queries/backupCoverage'
import { databaseKeys, fetchDatabases } from '../../queries/databases'
import { devModeQueryOptions } from '../../queries/devMode'
import { useFleetResourceUsage } from '../../queries/fleetResourceUsage'
import { useMeshConnectivity } from '../../queries/nodeMoves'
import { useNodeDomains } from '../../queries/nodeOnboarding'
import { useNodeListOptional } from '../../queries/nodes'
import { useNodeAllocations } from '../../queries/placementDecision'
import { useProjectListOptional } from '../../queries/projects'
import { WhatIfDialog } from '../canvas/zones/WhatIfDialog'
import {
  buildServers,
  groupByCloud,
  zoneRisks,
  type ZoneServer,
} from '../canvas/zones/zoneModel'
import { ZoneHeadline } from '../canvas/zones/ZoneHeadline'
import { ZoneStage } from '../canvas/zones/ZoneStage'
import { PageTemplate } from '../shell/PageTemplate'
import { fleetEntries, inProject } from './fleetMapModel'
import { FleetZones } from './FleetZones'
import { LeadershipView } from './LeadershipView'
import { leadershipRisks, plainServers } from './leadershipModel'

export type FleetView = 'map' | 'leadership'

export function FleetMap({
  project,
  onProjectChange,
  view = 'map',
  onViewChange,
}: {
  // Null shows every project.
  project: string | null
  onProjectChange: (project: string | null) => void
  view?: FleetView
  onViewChange?: (view: FleetView) => void
}) {
  const lead = view === 'leadership'
  const { t } = useTranslation('fleetMap')
  const tc = useUntypedNamespaceT('canvas')
  const { t: tCommon } = useTranslation('common')
  const devMode = useQuery(devModeQueryOptions())
  // Unscoped on purpose: the header's environment filter must not hide placement.
  const apps = useQuery({
    queryKey: appKeys.list('', ''),
    queryFn: () => fetchApps('', ''),
  })
  const databases = useQuery({
    queryKey: databaseKeys.list('', ''),
    queryFn: () => fetchDatabases('', ''),
  })
  const projects = useProjectListOptional()
  const nodeList = useNodeListOptional()
  const usage = useFleetResourceUsage()
  const allocations = useNodeAllocations()
  const domains = useNodeDomains()
  const coverage = useBackupCoverage()
  const mesh = useMeshConnectivity()
  const [showLinks, setShowLinks] = useState(true)
  const [hideIdle, setHideIdle] = useState(false)
  const [simulating, setSimulating] = useState<ZoneServer | null>(null)

  const entries = useMemo(
    () => fleetEntries(apps.data ?? [], databases.data ?? []),
    [apps.data, databases.data],
  )
  const shown = useMemo(() => inProject(entries, project), [entries, project])
  const localTotal = entries.filter(
    (e) => e.nodeId === '' || e.nodeId === 'local',
  ).length
  const allServers = buildServers(
    nodeList.data ?? [],
    shown,
    usage.data?.nodes,
    localTotal,
  ).map((s, i) => ({
    ...s,
    // Without the node list only an id is known, which names nothing.
    name: !s.node && !s.isLocal ? t('otherServer', { index: i + 1 }) : s.name,
    // Unfiltered, every workload is on screen, so nothing is "elsewhere".
    otherCount: project === null ? 0 : s.otherCount,
  }))
  const servers = hideIdle
    ? allServers.filter((s) => s.workloads.length > 0)
    : allServers
  const zones = groupByCloud(servers)

  const title = t('title')
  if (devMode.data && !devMode.data.experimental?.includes('canvas')) {
    return (
      <PageTemplate title={title} description={t('subtitle')}>
        <p className="text-sm text-muted-foreground">{t('off')}</p>
        <Button
          render={
            <Link to={BETA_FEATURES_PATH} search={lockedSearch('canvas')} />
          }
        >
          {t('turnOn')}
        </Button>
      </PageTemplate>
    )
  }

  const forbidden =
    nodeList.error instanceof ApiError && nodeList.error.status === 403
  const loadError =
    apps.error?.message ??
    databases.error?.message ??
    (forbidden ? undefined : nodeList.error?.message)
  const pending = apps.isPending || databases.isPending || nodeList.isPending

  const stats = [
    { id: 'servers', value: servers.length },
    { id: 'clouds', value: zones.filter((z) => z.provider).length },
    {
      id: 'regions',
      value: zones.flatMap((z) => z.regions.filter((r) => r.region)).length,
    },
    { id: 'workloads', value: shown.length },
  ]
  const placementRisks = (domains.data?.risks ?? [])
    .filter((r) => shown.some((w) => w.name === r.name))
    .map((r) => ({
      key: `${r.kind}:${r.name}`,
      id: r.kind,
      name: r.name,
      replicas: r.replicas,
    }))
  const risks = [
    ...zoneRisks(servers, coverage.data?.resources ?? []),
    ...placementRisks,
  ]
  const plain = plainServers(allServers, (index) => t('otherServer', { index }))
  const options = [
    { id: null, name: t('allProjects'), total: entries.length },
    ...(projects.data ?? []).map((p) => ({
      id: p.id,
      name: p.name,
      total: inProject(entries, p.id).length,
    })),
  ]

  return (
    <PageTemplate title={title} description={t('subtitle')} width="full">
      <div className="flex flex-wrap items-center gap-2">
        <div
          role="group"
          aria-label={t('filter')}
          className="flex min-w-0 flex-wrap gap-1"
        >
          {options.map((o) => (
            <Button
              key={o.id ?? ''}
              type="button"
              size="sm"
              variant={o.id === project ? 'secondary' : 'ghost'}
              aria-pressed={o.id === project}
              onClick={() => onProjectChange(o.id)}
              className="h-auto max-w-full whitespace-normal"
            >
              <span className="min-w-0 break-all">{o.name}</span>
              <span className="text-muted-foreground tabular-nums">
                {o.total}
              </span>
            </Button>
          ))}
        </div>
        <div className="ml-auto flex flex-wrap items-center gap-1">
          <SegmentedControl<FleetView>
            aria-label={t('view')}
            value={view}
            onValueChange={(next) => onViewChange?.(next)}
            options={[
              { value: 'map', label: t('viewMap') },
              { value: 'leadership', label: t('viewLeadership') },
            ]}
          />
          <Button
            className={lead ? 'hidden' : undefined}
            type="button"
            size="sm"
            variant={showLinks ? 'secondary' : 'ghost'}
            aria-pressed={showLinks}
            onClick={() => setShowLinks((v) => !v)}
          >
            {t('links')}
          </Button>
          <Button
            className={lead ? 'hidden' : undefined}
            type="button"
            size="sm"
            variant={hideIdle ? 'secondary' : 'ghost'}
            aria-pressed={hideIdle}
            onClick={() => setHideIdle((v) => !v)}
          >
            {t('hideIdle')}
          </Button>
        </div>
      </div>

      {forbidden ? (
        <p className="text-sm text-muted-foreground">{t('noServerAccess')}</p>
      ) : null}
      {loadError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {tc('zones.loadError', { reason: loadError })}
          </AlertDescription>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              for (const q of [apps, databases, nodeList]) {
                if (q.isError) void q.refetch()
              }
            }}
          >
            {tCommon('routeError.unreachable.retry')}
          </Button>
        </Alert>
      ) : null}

      {pending ? (
        <p role="status" className="text-sm text-muted-foreground">
          {tc('zones.loading')}
        </p>
      ) : lead ? (
        <LeadershipView
          shown={shown}
          servers={plain}
          risks={leadershipRisks(
            plain,
            shown,
            coverage.data?.resources ?? [],
            placementRisks,
          )}
          unchecked={!coverage.data}
        />
      ) : (
        <>
          <ZoneHeadline stats={stats} risks={risks} />
          <div className="flex h-[calc(100dvh-20rem)] min-h-[32rem] flex-col overflow-hidden rounded-2xl border border-border bg-muted/20">
            <ZoneStage>
              <FleetZones
                zones={zones}
                allocations={allocations.data?.nodes ?? []}
                mesh={showLinks ? mesh.data : undefined}
                onWhatIf={setSimulating}
              />
            </ZoneStage>
          </div>
        </>
      )}

      {simulating ? (
        <WhatIfDialog server={simulating} onClose={() => setSimulating(null)} />
      ) : null}
    </PageTemplate>
  )
}

// ref: aefe63ea52b7
