import { useTranslation } from 'react-i18next'
import { useDiskHistory } from '../../queries/diskHistory'
import { useDockerHealthPoll } from '../../queries/systemStatus'
import { MIN_FORECAST_DAYS } from '../storage/trendModel'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import {
  CLEANUP_SETTING_KEYS,
  CLEANUP_LOW_DISK_KEY,
  CLEANUP_TARGET_FREE_KEY,
  DEFAULT_LOW_DISK_PERCENT,
  DEFAULT_TARGET_FREE_PERCENT,
  assessCleanupDisk,
  autoSetting,
  percentSetting,
} from '../../lib/cleanupDisk'
import type { CleanupTarget } from '../../types/cleanup'
import { CleanupAutoSettings } from './CleanupAutoSettings'
import { CleanupCategoryBreakdown } from './CleanupCategoryBreakdown'
import { CleanupDiskBar } from './CleanupDiskBar'
import { CleanupRecentRuns } from './CleanupRecentRuns'

/** Disk summary, what cleanup holds per category, the auto settings and recent removals. */
export function CleanupDiskPanel({
  targets,
  canEdit,
}: {
  targets: CleanupTarget[]
  canEdit: boolean
}) {
  const { t } = useTranslation('janitor')
  const status = useDockerHealthPoll()
  const forecast = useDiskHistory(30).data?.forecast
  const fullInDays =
    forecast && forecast.basis_days >= MIN_FORECAST_DAYS
      ? forecast.days_until_full
      : null
  const settings = useRuntimeSettings([...CLEANUP_SETTING_KEYS])
  const list = settings.data?.settings
  const low = percentSetting(
    list,
    CLEANUP_LOW_DISK_KEY,
    DEFAULT_LOW_DISK_PERCENT,
  )
  const target = percentSetting(
    list,
    CLEANUP_TARGET_FREE_KEY,
    DEFAULT_TARGET_FREE_PERCENT,
  )
  const disk = assessCleanupDisk(
    status.data?.data_dir_total_bytes,
    status.data?.data_dir_free_bytes,
    low,
  )
  return (
    <div className="space-y-4">
      {disk ? <CleanupDiskBar disk={disk} lowFreePercent={low} /> : null}
      {typeof fullInDays === 'number' ? (
        <p className="text-sm font-medium text-foreground">
          {t('status.forecast', {
            count: Math.max(1, Math.round(fullInDays)),
          })}
        </p>
      ) : null}
      <CleanupCategoryBreakdown targets={targets} canEdit={canEdit} />
      <div className="grid gap-4 lg:grid-cols-2">
        <CleanupAutoSettings
          key={`${low}-${target}`}
          auto={autoSetting(list)}
          low={low}
          target={target}
          canEdit={canEdit}
        />
        <CleanupRecentRuns targets={targets} />
      </div>
    </div>
  )
}

// ref: 71dd8638ab2b
