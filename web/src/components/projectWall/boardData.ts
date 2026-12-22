import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { appKeys, fetchApps } from '../../queries/apps'
import { databaseKeys, fetchDatabases } from '../../queries/databases'
import { deploymentKeys } from '../../queries/deployments'
import { ApiError } from '../../lib/apiError'
import { pollMs } from '../../lib/pollTier'
import type { AppListEntry } from '../../types/appDetail'
import type { DatabaseListEntry } from '../../types/databaseDetail'
import type { Deployment, DeploymentListPage } from '../../types/deployment'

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

/** Unscoped apps, databases and recent deploys shared by every card on the page. */
export function useBoardData() {
  const apps = useQuery({
    queryKey: appKeys.list(),
    queryFn: () => fetchApps(),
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
    refetchInterval: pollMs('steady'),
  })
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
    }
  }, [apps.data, databases.data, page.data, page.dataUpdatedAt])
}

export type BoardData = ReturnType<typeof useBoardData>

// ref: 4a247aae296e
