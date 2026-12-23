import type { BackupTarget } from '../../types/backupTarget'
import type {
  CoveragePlace,
  CoverageRow,
  CoverageTarget,
} from '../../types/backupCoverage'
import type { NodeResource } from '../../types/nodeDetail'

/** Where a copy sits relative to the server holding the data. */
export type CopySite = 'same' | 'otherServer' | 'offsite' | 'unknown'

/** onlyHere means the single backup copy shares the data's server. */
export type Exposure = 'noCopy' | 'onlyHere' | 'onlyOne' | 'several'

export interface Placement {
  node_id?: string
  node_name?: string
  node_is_local?: boolean
}

export interface ServerInfo {
  name?: string
  region?: string
}

export interface CopyView {
  key: string
  name?: string
  provider?: string
  status: CoveragePlace['status']
  site: CopySite
  region?: string
}

export interface PlaceView {
  row: CoverageRow
  server: ServerInfo
  copies: CopyView[]
  exposure: Exposure
}

export function placementKey(row: CoverageRow): string {
  return row.kind === 'volume'
    ? `volume:${row.app_name ?? ''}`
    : `database:${row.name}`
}

function regionOf(node: NodeResource | undefined): string | undefined {
  return [node?.region, node?.zone].filter(Boolean).join(' / ') || undefined
}

function siteOf(provider: string | undefined, isLocal?: boolean): CopySite {
  // Only hosted object storage is known to be away from the servers.
  if (provider === 'aws' || provider === 'r2') return 'offsite'
  if (provider === 'local') {
    if (isLocal === undefined) return 'unknown'
    return isLocal ? 'same' : 'otherServer'
  }
  return 'unknown'
}

export function buildPlaceViews({
  rows,
  targets,
  details,
  nodes,
  placements,
}: {
  rows: CoverageRow[]
  targets: CoverageTarget[]
  details: BackupTarget[]
  nodes: NodeResource[]
  placements: Map<string, Placement>
}): PlaceView[] {
  const control = nodes.find((n) => n.is_local)
  const views = rows
    .filter((row) => !row.scratch)
    .map((row): PlaceView => {
      const at = placements.get(placementKey(row))
      const node = at?.node_is_local
        ? control
        : nodes.find((n) => n.id === at?.node_id)
      const copies = (row.places ?? []).map((place): CopyView => {
        const target = targets.find((x) => x.id === place.target_id)
        const detail = details.find((x) => x.id === place.target_id)
        const local = target?.provider === 'local'
        const region = local ? regionOf(control) : detail?.region
        return {
          key: `${place.role}:${place.target_id}`,
          name: target?.name,
          provider: target?.provider,
          status: place.status,
          site: siteOf(target?.provider, at && Boolean(at.node_is_local)),
          region: region === 'auto' ? undefined : region,
        }
      })
      const held = row.copies ?? 0
      const onlyHere = copies.every(
        (c) => c.status !== 'succeeded' || c.site === 'same',
      )
      return {
        row,
        server: {
          name: at?.node_name ?? node?.name,
          region: regionOf(node),
        },
        copies,
        exposure:
          held === 0
            ? 'noCopy'
            : held > 1
              ? 'several'
              : onlyHere
                ? 'onlyHere'
                : 'onlyOne',
      }
    })
  const rank: Record<Exposure, number> = {
    onlyHere: 0,
    noCopy: 1,
    onlyOne: 2,
    several: 3,
  }
  return views.sort((a, b) => rank[a.exposure] - rank[b.exposure])
}

// ref: b07e48c73e3b
