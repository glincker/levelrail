import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { isBrandIconName } from '@/components/BrandIcon'
import { brandOfNode } from '@/lib/infraCanvasLayout'
import { useBackupCoverage } from '../../../queries/backupCoverage'
import { useFleetResourceUsage } from '../../../queries/fleetResourceUsage'
import { appKeys, fetchApps } from '../../../queries/apps'
import { databaseKeys, fetchDatabases } from '../../../queries/databases'
import { useNodeDomains } from '../../../queries/nodeOnboarding'
import { useNodeListOptional } from '../../../queries/nodes'
import { useNodeAllocations } from '../../../queries/placementDecision'
import type { ProjectTopologyNode } from '../../../types/projectTopology'
import { buildServers, groupByCloud, type ZoneWorkload } from './zoneModel'

// Where the project's apps and databases run, shared by the servers and overview lenses.
export function useZoneModel(graphNodes: ProjectTopologyNode[]) {
  const nodeList = useNodeListOptional()
  // Unscoped on purpose: the header's environment filter must not hide placement.
  const apps = useQuery({
    queryKey: appKeys.list('', ''),
    queryFn: ({ signal }) => fetchApps('', '', signal),
  })
  const databases = useQuery({
    queryKey: databaseKeys.list('', ''),
    queryFn: () => fetchDatabases('', ''),
  })
  const allocations = useNodeAllocations()
  const domains = useNodeDomains()
  const usage = useFleetResourceUsage()
  const coverage = useBackupCoverage()

  const workloads = useMemo(() => {
    const out: ZoneWorkload[] = []
    const engines = new Map(
      (databases.data ?? []).map((d) => [d.name, d.engine]),
    )
    for (const n of graphNodes) {
      if (n.draft || n.ghost) continue
      if (n.kind !== 'app' && n.kind !== 'database') continue
      const row =
        n.kind === 'app'
          ? apps.data?.find((a) => a.name === n.label)
          : databases.data?.find((d) => d.name === n.label)
      // An app on a Kubernetes cluster runs on none of these servers.
      if (row && 'target' in row && row.target) continue
      const chosen = row && 'icon' in row ? row.icon : undefined
      out.push({
        brand:
          chosen && isBrandIconName(chosen) ? chosen : brandOfNode(n, engines),
        kind: n.kind,
        name: n.label,
        status: row?.status ?? n.status,
        nodeId: row?.node_id ?? '',
      })
    }
    return out
  }, [graphNodes, apps.data, databases.data])

  const localTotal = [
    ...(apps.data ?? []).filter((a) => !a.target),
    ...(databases.data ?? []),
  ].filter((r) => r.node_is_local || !r.node_id).length
  const servers = useMemo(
    () =>
      buildServers(
        nodeList.data ?? [],
        workloads,
        usage.data?.nodes,
        localTotal,
      ),
    [nodeList.data, workloads, usage.data, localTotal],
  )
  const zones = useMemo(() => groupByCloud(servers), [servers])
  const domainRisks = (domains.data?.risks ?? [])
    .filter((r) => workloads.some((w) => w.name === r.name))
    .map((r) => ({
      key: `${r.kind}:${r.name}`,
      id: r.kind,
      name: r.name,
      replicas: r.replicas,
    }))

  return {
    nodeList,
    apps,
    databases,
    usage,
    coverage,
    allocations,
    workloads,
    servers,
    zones,
    domainRisks,
    pending:
      nodeList.isPending ||
      apps.isPending ||
      databases.isPending ||
      usage.isPending,
    loadError:
      nodeList.error?.message ??
      apps.error?.message ??
      databases.error?.message,
  }
}

// ref: 7e4cdb007efe
