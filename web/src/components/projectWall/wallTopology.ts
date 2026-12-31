import { useQuery } from '@tanstack/react-query'
import {
  fetchProjectTopology,
  projectTopologyKeys,
} from '../../queries/projectTopology'
import type { ProjectTopologyGraph } from '../../types/projectTopology'

const parsed = Number(import.meta.env.VITE_WALL_TOPOLOGY_CONCURRENCY)
const MAX_IN_FLIGHT = Number.isFinite(parsed) && parsed > 0 ? parsed : 3

let inFlight = 0
const waiting: Array<() => void> = []

// A wall of many projects must not fire every topology call at once.
async function limited<T>(run: () => Promise<T>): Promise<T> {
  if (inFlight >= MAX_IN_FLIGHT)
    await new Promise<void>((resolve) => waiting.push(resolve))
  inFlight += 1
  try {
    return await run()
  } finally {
    inFlight -= 1
    waiting.shift()?.()
  }
}

export function useWallTopology(projectId: string, enabled: boolean) {
  return useQuery<ProjectTopologyGraph>({
    queryKey: projectTopologyKeys.detail(projectId),
    queryFn: ({ signal }) =>
      limited(() => fetchProjectTopology(projectId, signal)),
    enabled,
    staleTime: 30_000,
  })
}

export interface WallSummary {
  online: number
  total: number
  databases: string[]
}

// Only apps and databases count as workloads; domains, volumes and hosts are context.
export function summarize(graph: ProjectTopologyGraph): WallSummary {
  const work = graph.nodes.filter(
    (n) => n.kind === 'app' || n.kind === 'database',
  )
  return {
    online: work.filter((n) => n.status?.variant === 'success').length,
    total: work.length,
    databases: work.filter((n) => n.kind === 'database').map((n) => n.label),
  }
}

// ref: 33009d4cfab5
