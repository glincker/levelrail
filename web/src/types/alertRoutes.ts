import type { AlertRuleKind } from './alerts'

export const ROUTE_SEVERITIES = ['info', 'warning', 'critical'] as const

export interface AlertRoute {
  id: string
  name: string
  position: number
  enabled: boolean
  default: boolean
  continue: boolean
  app?: string
  project_id?: string
  team_id?: string
  severity?: string
  kind?: string
  channel_id: string
  created_by?: string
}

export type AlertRouteRequest = Required<Omit<AlertRoute, 'id' | 'created_by'>>

export interface AlertRoutePreviewParams {
  app?: string
  severity?: string
  kind?: string
  rule_channel_id?: string
}

export interface AlertRoutePreviewEntry {
  route_id: string
  route_name: string
  channel_id: string
  channel_name?: string
  reason: string
}

export interface AlertRoutePreview {
  deliver: AlertRoutePreviewEntry[]
  skipped: AlertRoutePreviewEntry[]
  inbox_only: boolean
}

// Exhaustive by type: a new rule kind fails the build until it is listed.
export const ALERT_ROUTE_KINDS = Object.keys({
  app_unhealthy: 0,
  backup_failed: 0,
  backup_missing: 0,
  budget_threshold: 0,
  cert_expiry: 0,
  cert_served_mismatch: 0,
  cleanup_failing: 0,
  ups_on_battery: 0,
  query_watch: 0,
  control_plane_backup_stale: 0,
  cpu_pressure: 0,
  crashloop: 0,
  database_backup_missing: 0,
  database_backup_stale: 0,
  database_connections_high: 0,
  database_connections_saturated: 0,
  database_crash_loop: 0,
  volume_usage: 0,
  database_disk_growth: 0,
  database_disk_high: 0,
  database_down: 0,
  deploy_duration_regression: 0,
  secret_expiring: 0,
  cost_anomaly: 0,
  deploy_failed: 0,
  dns_credential_failing: 0,
  domain_health: 0,
  domain_registration_expiry: 0,
  domain_traffic_drop: 0,
  email_delivery_failing: 0,
  database_cache_hit_low: 0,
  database_long_queries: 0,
  job_failing: 0,
  log_archive_stale: 0,
  log_level_rate: 0,
  log_pattern: 0,
  mesh_link_down: 0,
  monitor_down: 0,
  monitor_unknown: 0,
  node_cert_expiring: 0,
  node_disk_space: 0,
  node_offline: 0,
  node_resource_usage: 0,
  oom_killed: 0,
  parked_domain_cert_expiry: 0,
  patch_status: 0,
  queue_backlog: 0,
  queue_failures: 0,
  registry_refresh_failing: 0,
  scheduled_task_failure: 0,
  scheduled_task_missed: 0,
  scheduled_task_running_long: 0,
  slo_burn: 0,
  threshold: 0,
  version_skew: 0,
  replica_lag: 0,
  backup_duration: 0,
} satisfies Record<AlertRuleKind, 0>)

// ref: e6599c0108db
