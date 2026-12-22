import type { TFunction } from 'i18next'

// Locale keys (observability.json, alertKinds) for each alert kind that
// needs a friendly label, description and "what to do" hint.
export const ALERT_KIND_COPY = {
  oom_killed: {
    label: 'alertKinds.oom_killed.label',
    description: 'alertKinds.oom_killed.description',
    action: 'alertKinds.oom_killed.action',
  },
  backup_failed: {
    label: 'alertKinds.backup_failed.label',
    description: 'alertKinds.backup_failed.description',
    action: 'alertKinds.backup_failed.action',
  },
  deploy_failed: {
    label: 'alertKinds.deploy_failed.label',
    description: 'alertKinds.deploy_failed.description',
    action: 'alertKinds.deploy_failed.action',
  },
  job_failing: {
    label: 'alertKinds.job_failing.label',
    description: 'alertKinds.job_failing.description',
    action: 'alertKinds.job_failing.action',
  },
  monitor_down: {
    label: 'alertKinds.monitor_down.label',
    description: 'alertKinds.monitor_down.description',
    action: 'alertKinds.monitor_down.action',
  },
  monitor_unknown: {
    label: 'alertKinds.monitor_unknown.label',
    description: 'alertKinds.monitor_unknown.description',
    action: 'alertKinds.monitor_unknown.action',
  },
  database_down: {
    label: 'alertKinds.database_down.label',
    description: 'alertKinds.database_down.description',
    action: 'alertKinds.database_down.action',
  },
  database_backup_stale: {
    label: 'alertKinds.database_backup_stale.label',
    description: 'alertKinds.database_backup_stale.description',
    action: 'alertKinds.database_backup_stale.action',
  },
  database_disk_high: {
    label: 'alertKinds.database_disk_high.label',
    description: 'alertKinds.database_disk_high.description',
    action: 'alertKinds.database_disk_high.action',
  },
  database_connections_high: {
    label: 'alertKinds.database_connections_high.label',
    description: 'alertKinds.database_connections_high.description',
    action: 'alertKinds.database_connections_high.action',
  },
  database_crash_loop: {
    label: 'alertKinds.database_crash_loop.label',
    description: 'alertKinds.database_crash_loop.description',
    action: 'alertKinds.database_crash_loop.action',
  },
  volume_usage: {
    label: 'alertKinds.volume_usage.label',
    description: 'alertKinds.volume_usage.description',
    action: 'alertKinds.volume_usage.action',
  },
  database_disk_growth: {
    label: 'alertKinds.database_disk_growth.label',
    description: 'alertKinds.database_disk_growth.description',
    action: 'alertKinds.database_disk_growth.action',
  },
  database_connections_saturated: {
    label: 'alertKinds.database_connections_saturated.label',
    description: 'alertKinds.database_connections_saturated.description',
    action: 'alertKinds.database_connections_saturated.action',
  },
  database_cache_hit_low: {
    label: 'alertKinds.database_cache_hit_low.label',
    description: 'alertKinds.database_cache_hit_low.description',
    action: 'alertKinds.database_cache_hit_low.action',
  },
  database_long_queries: {
    label: 'alertKinds.database_long_queries.label',
    description: 'alertKinds.database_long_queries.description',
    action: 'alertKinds.database_long_queries.action',
  },
  database_backup_missing: {
    label: 'alertKinds.database_backup_missing.label',
    description: 'alertKinds.database_backup_missing.description',
    action: 'alertKinds.database_backup_missing.action',
  },
  node_disk_space: {
    label: 'alertKinds.node_disk_space.label',
    description: 'alertKinds.node_disk_space.description',
    action: 'alertKinds.node_disk_space.action',
  },
  email_delivery_failing: {
    label: 'alertKinds.email_delivery_failing.label',
    description: 'alertKinds.email_delivery_failing.description',
    action: 'alertKinds.email_delivery_failing.action',
  },
  cleanup_failing: {
    label: 'alertKinds.cleanup_failing.label',
    description: 'alertKinds.cleanup_failing.description',
    action: 'alertKinds.cleanup_failing.action',
  },
  mesh_link_down: {
    label: 'alertKinds.mesh_link_down.label',
    description: 'alertKinds.mesh_link_down.description',
    action: 'alertKinds.mesh_link_down.action',
  },
  ups_on_battery: {
    label: 'alertKinds.ups_on_battery.label',
    description: 'alertKinds.ups_on_battery.description',
    action: 'alertKinds.ups_on_battery.action',
  },
  secret_expiring: {
    label: 'alertKinds.secret_expiring.label',
    description: 'alertKinds.secret_expiring.description',
    action: 'alertKinds.secret_expiring.action',
  },
  cert_served_mismatch: {
    label: 'alertKinds.cert_served_mismatch.label',
    description: 'alertKinds.cert_served_mismatch.description',
    action: 'alertKinds.cert_served_mismatch.action',
  },
  cost_anomaly: {
    label: 'alertKinds.cost_anomaly.label',
    description: 'alertKinds.cost_anomaly.description',
    action: 'alertKinds.cost_anomaly.action',
  },
  query_watch: {
    label: 'alertKinds.query_watch.label',
    description: 'alertKinds.query_watch.description',
    action: 'alertKinds.query_watch.action',
  },
} as const

export type AlertKindCopyKind = keyof typeof ALERT_KIND_COPY

export function isAlertKindCopyKind(kind: string): kind is AlertKindCopyKind {
  return Object.prototype.hasOwnProperty.call(ALERT_KIND_COPY, kind)
}

// Unknown kinds fall back to the raw kind string, so new backend kinds
// still render something readable before their copy ships.
export function alertKindLabel(
  t: TFunction<'observability'>,
  kind: string,
): string {
  if (!isAlertKindCopyKind(kind)) return kind
  return t(ALERT_KIND_COPY[kind].label)
}
