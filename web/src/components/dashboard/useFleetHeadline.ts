import { useQuery } from '@tanstack/react-query'
import {
  CLEANUP_LOW_DISK_KEY,
  DEFAULT_LOW_DISK_PERCENT,
  assessCleanupDisk,
  percentSetting,
} from '../../lib/cleanupDisk'
import { attentionHref } from '../../lib/attentionSummary'
import { deploysSince, fleetWeather } from '../../lib/dashboardGreeting'
import {
  appSampleQueryOptions,
  appsSummaryQueryOptions,
} from '../../queries/appPages'
import { useBackupReadiness } from '../../queries/backupReadiness'
import { useFleetDeploys } from '../../queries/fleetTraffic'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { useDockerHealthPoll } from '../../queries/systemStatus'
import { useDashboardAttention } from './useDashboardAttention'

/** The live facts behind the greeting; anything not yet known stays undefined. */
export function useFleetHeadline(now: number) {
  const summaryQuery = useQuery(appsSummaryQueryOptions())
  const summary = summaryQuery.data
  const sample = useQuery(appSampleQueryOptions()).data
  const attention = useDashboardAttention()
  const status = useDockerHealthPoll().data
  const settings = useRuntimeSettings([CLEANUP_LOW_DISK_KEY])
  const readiness = useBackupReadiness().data

  const disk = assessCleanupDisk(
    status?.data_dir_total_bytes,
    status?.data_dir_free_bytes,
    percentSetting(
      settings.data?.settings,
      CLEANUP_LOW_DISK_KEY,
      DEFAULT_LOW_DISK_PERCENT,
    ),
  )
  const diskPercent =
    disk?.state === 'over' ? Math.round(disk.usedPercent) : undefined
  const backups = readiness
    ? readiness.summary.not_ready + readiness.summary.at_risk
    : 0
  const failing = summary?.failing ?? 0

  // Items already named by another clause are not repeated.
  const others = attention.visible.filter(
    (i) =>
      !(failing > 0 && ['app', 'deploy'].includes(i.target.kind)) &&
      !(diskPercent !== undefined && i.id.includes('disk')) &&
      !(backups > 0 && i.id.includes('backup')),
  )
  const top = others.find((i) => i.severity === 'critical') ?? others[0]

  // A partial sample would undercount, so deploys show only when it covers every app.
  const covered =
    summary !== undefined &&
    sample !== undefined &&
    sample.length >= summary.total
  const { byApp } = useFleetDeploys(covered ? sample.map((a) => a.name) : [])
  const deploysToday = deploysSince(Object.values(byApp).flat(), now)

  return {
    summary,
    updatedAt: summaryQuery.dataUpdatedAt,
    diskPercent,
    backups,
    top: top
      ? { title: top.title, href: attentionHref(top.target) }
      : undefined,
    more: Math.max(0, others.length - 1),
    deploysToday,
    weather: fleetWeather({
      failing: summary?.failing,
      level: attention.level,
      complete: !attention.isLoading && !attention.incomplete,
      problems: (diskPercent === undefined ? 0 : 1) + backups,
    }),
  }
}
