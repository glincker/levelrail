// Demo build history, so the Builds page filters and cache panels have rows.
import type {
  BuildCache,
  BuildCacheQuota,
  BuildCenter,
  BuildRow,
} from '../../queries/buildCenter'
import type { ScenarioData } from './scenarios'

const STATUSES = ['running', 'queued', 'succeeded', 'failed', 'succeeded']
const HOUR_MS = 3_600_000

function row(app: string, i: number): BuildRow {
  const status = STATUSES[i % STATUSES.length] ?? 'succeeded'
  const started = new Date(Date.now() - (i + 1) * HOUR_MS).toISOString()
  const done = status === 'succeeded' || status === 'failed'
  return {
    id: `b-${i + 1}`,
    app,
    status,
    source: i % 2 === 0 ? 'push' : 'manual',
    branch: 'main',
    commit_sha: `a1b2c3d${i}`,
    queued_at: started,
    started_at: started,
    duration_seconds: done ? 60 + i * 17 : undefined,
    platform: 'linux/amd64',
    error: status === 'failed' ? 'build step exited with code 1' : undefined,
    logs_path: `/apps/${app}/deploys/b-${i + 1}`,
    can_cancel: !done,
    can_retry: done,
  }
}

function center(data: ScenarioData): BuildCenter {
  const rows = data.apps.slice(0, 8).map((a, i) => row(a.name, i))
  const count = (s: string) => rows.filter((r) => r.status === s).length
  return {
    rows,
    counts: {
      queued: count('queued'),
      running: count('running'),
      finished: count('succeeded'),
      failed: count('failed'),
    },
    nodes: [],
    max_concurrent_per_node: 2,
    platforms: { host: 'linux/amd64', multi_platform: false },
  }
}

const CACHE: BuildCache = {
  node: '',
  supported: true,
  total_bytes: 3_200_000_000,
  in_use_bytes: 900_000_000,
  reclaimable_bytes: 2_300_000_000,
  record_count: 0,
  records: [],
  nodes: [],
  prune_age_hours: 168,
}

const QUOTA: BuildCacheQuota = {
  app_quota_gb: 10,
  reclaim_max_records: 500,
  supported: true,
  reclaims: [],
}

export function buildRead(data: ScenarioData, path: string): unknown {
  switch (path) {
    case '/api/v1/builds':
      return center(data)
    case '/api/v1/builds/cache':
      return CACHE
    case '/api/v1/builds/cache/quota':
      return QUOTA
    case '/api/v1/pipelines/cache-volumes':
      return { volumes: [], total_bytes: 0 }
    default:
      return undefined
  }
}
