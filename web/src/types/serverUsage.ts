// Mirrors internal/api/node_app_usage.go and disk_map.go.
export interface UsagePoint {
  timestamp: string
  value: number
}

export interface NodeAppUsageEntry {
  app: string
  memory_bytes: number
  cpu_percent: number
  memory_limit_bytes: number
  cpu: UsagePoint[]
  memory: UsagePoint[]
}

export interface NodeAppUsage {
  apps: NodeAppUsageEntry[]
}

export interface DiskMapApp {
  app: string
  image_bytes: number
  volume_bytes: number
  log_bytes: number
  total_bytes: number
  reclaim_image_ids: string[]
  reclaim_image_bytes: number
  logs_over_budget: boolean
}

export interface DiskMap {
  apps: DiskMapApp[]
  build_cache_bytes: number
  build_cache_reclaimable_bytes: number
  unavailable: string[]
}

// ref: d467c7dea4f3
