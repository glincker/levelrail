import { useTranslation } from 'react-i18next'
import { useBackupCoverage } from '../queries/backupCoverage'
import type { CoverageRow } from '../types/backupCoverage'

export function scheduledOn(rows: CoverageRow[], targetId: string): string[] {
  return rows
    .filter((r) => r.schedule && r.target_id === targetId)
    .map((r) =>
      r.kind === 'volume' && r.app_name ? `${r.app_name}/${r.name}` : r.name,
    )
}

// Only each resource's newest backup is known, so this is the latest of those.
export function lastWrittenTo(
  rows: CoverageRow[],
  targetId: string,
): string | undefined {
  return rows
    .filter((r) =>
      r.places?.some((p) => p.role === 'primary' && p.target_id === targetId),
    )
    .map((r) => r.last_backup_at ?? '')
    .filter(Boolean)
    .sort()
    .at(-1)
}

// One line for a delete confirm: which schedules still write to this target.
export function useScheduleUsageLine(
  targetId: string,
  enabled: boolean,
): string {
  const { t } = useTranslation('storageParts')
  const coverage = useBackupCoverage(enabled)
  if (coverage.isError) return t('targetUsage.checkFailed')
  if (!coverage.data) return t('targetUsage.checking')
  const names = scheduledOn(coverage.data.resources, targetId)
  return names.length
    ? t('targetUsage.scheduled', { names: names.join(', ') })
    : t('targetUsage.noSchedules')
}

// ref: ab69931b4f33
