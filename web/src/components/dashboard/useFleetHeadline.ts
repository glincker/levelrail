import { useQuery } from '@tanstack/react-query'
import {
  CLEANUP_LOW_DISK_KEY,
  DEFAULT_LOW_DISK_PERCENT,
  assessCleanupDisk,
  percentSetting,
} from '../../lib/cleanupDisk'
import { deploysSince } from '../../lib/dashboardGreeting'
import {
  appSampleQueryOptions,
  appsSummaryQueryOptions,
} from '../../queries/appPages'
import { useFleetDeploys } from '../../queries/fleetTraffic'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { useDockerHealthPoll } from '../../queries/systemStatus'

/** Disk use in percent once it is past the cleanup threshold, otherwise undefined. */
export function useDiskOver(): number | undefined {
  const status = useDockerHealthPoll().data
  const settings = useRuntimeSettings([CLEANUP_LOW_DISK_KEY])
  const disk = assessCleanupDisk(
    status?.data_dir_total_bytes,
    status?.data_dir_free_bytes,
    percentSetting(
      settings.data?.settings,
      CLEANUP_LOW_DISK_KEY,
      DEFAULT_LOW_DISK_PERCENT,
    ),
  )
  return disk?.state === 'over' ? Math.round(disk.usedPercent) : undefined
}

/** The live facts behind the greeting; anything not yet known stays undefined. */
export function useFleetHeadline(now: number) {
  const summaryQuery = useQuery(appsSummaryQueryOptions())
  const summary = summaryQuery.data
  const sample = useQuery(appSampleQueryOptions()).data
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
    deploysToday,
  }
}

// ref: ceb84f48dae0
