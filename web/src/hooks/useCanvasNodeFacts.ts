import { useMemo } from 'react'
import { useAppListOptional } from '../queries/apps'
import { useAppsMetrics } from '../queries/appsMetrics'
import { useDatabases } from '../queries/databases'
import { useFleetDeploys } from '../queries/fleetTraffic'
import {
  buildSeconds,
  nodeFacts,
  type CanvasFactsMap,
} from '../lib/canvasNodeFacts'
import { useReusedMap } from '../lib/stableEntries'
import type { ProjectTopologyGraph } from '../types/projectTopology'

// Joins the topology with the app, database, metrics and deploy lists the dashboard already polls.
export function useCanvasNodeFacts(
  graph: ProjectTopologyGraph,
): CanvasFactsMap {
  const apps = useAppListOptional()
  const databases = useDatabases()
  const metrics = useAppsMetrics()
  const appNames = useMemo(
    () =>
      graph.nodes
        .filter((n) => n.kind === 'app' && !n.draft)
        .map((n) => n.label),
    [graph.nodes],
  )
  const deploys = useFleetDeploys(appNames)
  // byApp is rebuilt every render, so memo on the one derived value cards show.
  const buildKey = appNames
    .map((n) => buildSeconds(deploys.byApp[n]) ?? '')
    .join(',')
  const facts = useMemo(
    () =>
      nodeFacts({
        nodes: graph.nodes,
        edges: graph.edges,
        apps: apps.data ?? [],
        databases: databases.data ?? [],
        metrics: metrics.data ?? [],
        attempts: deploys.byApp,
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [graph, apps.data, databases.data, metrics.data, buildKey],
  )
  return useReusedMap(facts)
}

// ref: ae33972b9ff5
