import { useMemo } from 'react'
import { useFleetDeploys } from '../queries/fleetTraffic'
import { deployState, type CanvasDeployState } from '../lib/canvasFlows'
import type { ProjectTopologyGraph } from '../types/projectTopology'

// Same query keys as the node facts, so this adds no requests; keyed by node id.
export function useCanvasDeployState(
  graph: ProjectTopologyGraph,
): ReadonlyMap<string, CanvasDeployState> {
  const apps = useMemo(
    () => graph.nodes.filter((n) => n.kind === 'app' && !n.draft),
    [graph.nodes],
  )
  const deploys = useFleetDeploys(apps.map((n) => n.label))
  const states = apps.map((n) => deployState(deploys.byApp[n.label]))
  // byApp is rebuilt every render, so memo on the derived values only.
  const key = states
    .map((s) =>
      s
        ? `${s.runningId ?? ''}:${s.failed ? 1 : 0}:${s.rollbackTo ?? ''}:${s.awaitingApproval ? 1 : 0}:${s.lastDeployAt ?? ''}`
        : '',
    )
    .join(',')
  return useMemo(
    () => {
      const out = new Map<string, CanvasDeployState>()
      apps.forEach((n, i) => {
        const s = states[i]
        if (s) out.set(n.id, s)
      })
      return out
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [apps, key],
  )
}

// ref: d0a9f9d4bb26
