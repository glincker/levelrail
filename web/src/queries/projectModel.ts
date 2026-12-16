// One project model for Dashboard and Canvas: membership and status come from
// the topology payload, row-only fields (image, description, stack tag) stay
// on the shared list queries because topology does not carry them.

import { useMemo } from 'react'
import { useSuspenseQuery } from '@tanstack/react-query'
import { appListQueryOptions } from './apps'
import { databaseListQueryOptions } from './databases'
import { projectTopologyQueryOptions } from './projectTopology'
import { pollMs } from '@/lib/pollTier'
import type { AppListEntry } from '../types/appDetail'
import type { DatabaseListEntry } from '../types/databaseDetail'
import type {
  ProjectTopologyNode,
  ProjectTopologyStatus,
} from '../types/projectTopology'

export type ProjectModelKind = 'app' | 'database' | 'service'

export interface ProjectModelNode {
  id: string
  kind: ProjectModelKind
  name: string
  status?: ProjectTopologyStatus
}

export interface ProjectModel {
  nodes: ProjectModelNode[]
  apps: AppListEntry[]
  databases: DatabaseListEntry[]
  services: ProjectModelNode[]
}

function kindOf(n: ProjectTopologyNode): ProjectModelKind {
  if (n.kind === 'app') return 'app'
  if (n.kind === 'database') return 'database'
  return 'service'
}

// Topology ids are "app:<name>" and "database:<name>"; the label is the name.
export function toModelNode(n: ProjectTopologyNode): ProjectModelNode {
  return { id: n.id, kind: kindOf(n), name: n.label, status: n.status }
}

export function useProjectModel(projectId: string): ProjectModel {
  const { data: graph } = useSuspenseQuery({
    ...projectTopologyQueryOptions(projectId),
    refetchInterval: pollMs('steady'),
  })
  const { data: appList } = useSuspenseQuery(appListQueryOptions())
  const { data: databaseList } = useSuspenseQuery(databaseListQueryOptions())

  return useMemo(() => {
    const nodes = graph.nodes.filter((n) => !n.draft).map(toModelNode)
    const byName = (kind: ProjectModelKind) =>
      new Map(
        nodes.filter((n) => n.kind === kind).map((n) => [n.name, n] as const),
      )
    const appNodes = byName('app')
    const dbNodes = byName('database')
    // Topology status wins so both views agree between refetches.
    const apps = appList.flatMap((a) => {
      const n = appNodes.get(a.name)
      return n ? [{ ...a, status: n.status ?? a.status }] : []
    })
    const databases = databaseList.flatMap((d) => {
      const n = dbNodes.get(d.name)
      return n ? [{ ...d, status: n.status ?? d.status }] : []
    })
    return {
      nodes,
      services: nodes.filter((n) => n.kind === 'service'),
      apps,
      databases,
    }
  }, [graph, appList, databaseList])
}

// ref: 7aa03f9e9388
