import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'
import { formatBytes } from '@/lib/format'
import { SettingRow } from '../settingsKit/SettingRow'
import type { SystemStatus } from '@/queries/systemStatus'

export function DiskUsageSkeleton() {
  return (
    <Card>
      <CardHeader>
        <div className="flex items-center gap-3">
          <Skeleton className="size-8 shrink-0 rounded-lg" />
          <div className="space-y-2">
            <Skeleton className="h-4 w-32" />
            <Skeleton className="h-3.5 w-56" />
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-2">
        <Skeleton className="h-2 w-full rounded-full" />
        <Skeleton className="h-3.5 w-48" />
      </CardContent>
    </Card>
  )
}

// Only fills in when the backend reported disk usage, so a fabricated 0/0 bar never shows.
export function DiskUsageCard({ status }: { status: SystemStatus }) {
  const { t } = useTranslation('settingsSections')
  const total = status.data_dir_total_bytes
  const free = status.data_dir_free_bytes
  if (!total || !free) {
    return (
      <p className="px-4 py-3 text-sm text-muted-foreground">
        {t('general.sections.storage.unavailable')}
      </p>
    )
  }
  const used = total - free
  const percent = Math.round((used / total) * 100)
  return (
    <SettingRow
      label={t('general.sections.storage.dataDir')}
      hint={t('general.sections.storage.dataDirHint')}
    >
      <Progress value={percent} />
      <p className="mt-2 text-xs text-muted-foreground tabular-nums">
        {t('general.sections.storage.usedPercent', {
          used: formatBytes(used),
          total: formatBytes(total),
          percent,
          free: formatBytes(free),
        })}
      </p>
    </SettingRow>
  )
}
