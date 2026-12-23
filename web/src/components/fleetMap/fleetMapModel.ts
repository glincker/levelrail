import { isBrandIconName } from '@/components/BrandIcon'
import { engineBrand } from '@/lib/engineBrand'
import type { AppListEntry } from '../../types/appDetail'
import type { DatabaseListEntry } from '../../types/databaseDetail'
import type { ZoneWorkload } from '../canvas/zones/zoneModel'

export interface FleetEntry extends ZoneWorkload {
  projectId: string
}

export function fleetEntries(
  apps: readonly AppListEntry[],
  databases: readonly DatabaseListEntry[],
): FleetEntry[] {
  return [
    // An app on a Kubernetes cluster runs on none of these servers.
    ...apps
      .filter((a) => !a.target)
      .map((a) => ({
        kind: 'app' as const,
        name: a.name,
        projectId: a.project_id ?? '',
        nodeId: a.node_id ?? '',
        status: a.status,
        brand:
          a.icon && isBrandIconName(a.icon) ? a.icon : engineBrand(a.image),
      })),
    ...databases.map((d) => ({
      kind: 'database' as const,
      name: d.name,
      projectId: d.project_id ?? '',
      nodeId: d.node_id ?? '',
      status: d.status,
      brand: engineBrand(d.engine),
    })),
  ]
}

// Null means every project.
export function inProject(
  entries: readonly FleetEntry[],
  project: string | null,
): FleetEntry[] {
  return project === null
    ? [...entries]
    : entries.filter((e) => e.projectId === project)
}

// ref: 83c4615ed692
