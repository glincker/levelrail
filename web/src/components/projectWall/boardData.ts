import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { appKeys, fetchApps } from '../../queries/apps'
import { databaseKeys, fetchDatabases } from '../../queries/databases'
import { deploymentKeys } from '../../queries/deployments'
import { ApiError } from '../../lib/apiError'
import { topicPollMs } from '../../lib/pollTier'
import { nodeProviderBrand } from '../../lib/providerBrands'
import { useCostMonthly, type CostMonthly } from '../../queries/costMonthly'
import { useNodeListOptional } from '../../queries/nodes'
import { isBrandIconName, type BrandIconName } from '../BrandIcon'
import { buildServers, groupByCloud } from '../canvas/zones/zoneModel'
import { fleetEntries, inProject } from '../fleetMap/fleetMapModel'
import type { AppListEntry } from '../../types/appDetail'
import type { DatabaseListEntry } from '../../types/databaseDetail'
import type { Deployment, DeploymentListPage } from '../../types/deployment'
import type { NodeResource } from '../../types/nodeDetail'

function envInt(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

export const ACTIVITY_DAYS = envInt(
  import.meta.env.VITE_PROJECTS_ACTIVITY_DAYS,
  14,
)
// The server caps a page at 200.
const DEPLOY_LIMIT = envInt(import.meta.env.VITE_PROJECTS_DEPLOY_LIMIT, 200)
export const RECENT_SHOWN = envInt(import.meta.env.VITE_PROJECTS_RECENT, 5)
export const UNASSIGNED_SHOWN = envInt(
  import.meta.env.VITE_PROJECTS_UNASSIGNED,
  5,
)

async function fetchBoardDeploys(): Promise<DeploymentListPage> {
  const res = await fetch(
    `/api/v1/deployments?since=${String(ACTIVITY_DAYS)}d&limit=${String(DEPLOY_LIMIT)}`,
  )
  if (!res.ok) throw new ApiError(res.status, 'list deployments failed')
  return (await res.json()) as DeploymentListPage
}

export interface Health {
  total: number
  online: number
  failing: number
}

export function healthOf(
  items: readonly { status?: { variant: string } }[],
): Health {
  return {
    total: items.length,
    online: items.filter((i) => i.status?.variant === 'success').length,
    failing: items.filter((i) => i.status?.variant === 'destructive').length,
  }
}

export interface DayBucket {
  day: number
  total: number
  failed: number
}

const dayStart = (ms: number) => new Date(ms).setHours(0, 0, 0, 0)

// A truncated page does not cover the whole window, so days before its oldest row are dropped.
export function dayBuckets(
  deploys: readonly Deployment[],
  now: number,
  since = 0,
  days = ACTIVITY_DAYS,
): DayBucket[] {
  const out: DayBucket[] = []
  for (let back = days - 1; back >= 0; back -= 1) {
    const d = new Date(dayStart(now))
    d.setDate(d.getDate() - back)
    if (d.getTime() >= dayStart(since))
      out.push({ day: d.getTime(), total: 0, failed: 0 })
  }
  for (const dep of deploys) {
    const at = dayStart(Date.parse(dep.started_at))
    const bucket = out.find((b) => b.day === at)
    if (!bucket) continue
    bucket.total += 1
    if (dep.status === 'failed') bucket.failed += 1
  }
  return out
}

export interface Footprint {
  servers: number
  clouds: { provider: string; brand: BrandIconName }[]
}

/** Servers a project runs on, and the clouds we have a logo for. */
export function footprintOf(
  nodes: readonly NodeResource[],
  apps: readonly AppListEntry[],
  databases: readonly DatabaseListEntry[],
  projectId: string,
): Footprint {
  const used = buildServers(
    nodes,
    inProject(fleetEntries(apps, databases), projectId),
  ).filter((s) => s.workloads.length > 0)
  return {
    servers: used.length,
    clouds: groupByCloud(used).flatMap(({ provider }) => {
      const brand = nodeProviderBrand(provider)
      return isBrandIconName(brand) ? [{ provider, brand }] : []
    }),
  }
}

// Null when nothing is priced, so a card never shows a made up zero.
export function costOf(report: CostMonthly | undefined, projectId: string) {
  const row = report?.projects.find((p) => p.project_id === projectId)
  if (!report || !row || row.total <= 0) return null
  return { total: row.total, currency: report.currency, month: report.month }
}

/** Unscoped apps, databases and recent deploys shared by every card on the page. */
export function useBoardData() {
  const apps = useQuery({
    queryKey: appKeys.list(),
    queryFn: ({ signal }) => fetchApps('', '', signal),
    retry: false,
  })
  const databases = useQuery({
    queryKey: databaseKeys.list('', ''),
    queryFn: () => fetchDatabases(),
    retry: false,
  })
  const page = useQuery({
    queryKey: [...deploymentKeys.all, 'project-board'],
    queryFn: fetchBoardDeploys,
    retry: false,
    refetchInterval: () => topicPollMs('steady', 'deploys'),
  })
  const nodes = useNodeListOptional()
  // No month asks for the last full one, so the figure does not move daily.
  const costs = useCostMonthly('')
  return useMemo(() => {
    const appList: AppListEntry[] = apps.data ?? []
    const dbList: DatabaseListEntry[] = databases.data ?? []
    const deploys = page.data?.items ?? []
    const truncated = Boolean(page.data?.next_cursor)
    // Fetch time stands in for "now" so render stays pure.
    const now = page.dataUpdatedAt
    const since = truncated
      ? Date.parse(deploys[deploys.length - 1]?.started_at ?? '')
      : 0
    const today = deploys.filter(
      (d) => dayStart(Date.parse(d.started_at)) === dayStart(now),
    ).length
    const projectByApp = new Map(
      appList.map((a) => [a.name, a.project_id ?? '']),
    )
    return {
      apps: appList,
      databases: dbList,
      deploys,
      projectByApp,
      now,
      since,
      today,
      todayIsFloor: truncated && since >= dayStart(now),
      ready: apps.data !== undefined && databases.data !== undefined,
      deploysReady: page.data !== undefined,
      nodes: nodes.data ?? [],
      costs: costs.data,
    }
  }, [
    apps.data,
    databases.data,
    page.data,
    page.dataUpdatedAt,
    nodes.data,
    costs.data,
  ])
}

export type BoardData = ReturnType<typeof useBoardData>

// ref: 4a247aae296e
