import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BlockStorageGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'
import { useDockerHealthPoll } from '../../queries/systemStatus'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import {
  CLEANUP_LOW_DISK_KEY,
  DEFAULT_LOW_DISK_PERCENT,
  DISK_STATE_TONE,
  assessCleanupDisk,
  percentSetting,
} from '../../lib/cleanupDisk'

/** Compact chip that shows only while disk use is at or past the cleanup threshold. */
export function DiskChip() {
  const { t } = useTranslation('cleanup')
  const status = useDockerHealthPoll()
  const settings = useRuntimeSettings([CLEANUP_LOW_DISK_KEY])
  const low = percentSetting(
    settings.data?.settings,
    CLEANUP_LOW_DISK_KEY,
    DEFAULT_LOW_DISK_PERCENT,
  )
  const disk = assessCleanupDisk(
    status.data?.data_dir_total_bytes,
    status.data?.data_dir_free_bytes,
    low,
  )
  if (!disk || disk.state !== 'over') return null
  const tone = TONE[DISK_STATE_TONE[disk.state]]
  return (
    <Link
      to="/storage"
      search={{ drawer: 'cleanup' }}
      title={t('disk.chip.title')}
      className={cn(
        'inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring',
        tone.soft,
        tone.border,
        tone.text,
      )}
    >
      <BlockStorageGlassIcon aria-hidden="true" size="1.2em" />
      {t('disk.chip.label', { percent: Math.round(disk.usedPercent) })}
    </Link>
  )
}

// ref: 6ccb6575b70b
