import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatBytes } from '@/lib/format'
import { ShareBar } from '../kit/ShareBar'
import { pressureLevel } from '../nodes/pressureLevels'
import type { SystemStatus } from '@/queries/systemStatus'

const LEVEL_TONE = { ok: 'ok', warn: 'warn', critical: 'error' } as const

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
    <div className="space-y-3 px-4 py-4">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 tabular-nums">
        <p className="text-2xl font-semibold text-foreground">
          {t('general.sections.storage.free', { free: formatBytes(free) })}
        </p>
        <p className="text-sm text-muted-foreground">
          {t('general.sections.storage.used', {
            used: formatBytes(used),
            total: formatBytes(total),
            percent,
          })}
        </p>
      </div>
      <ShareBar
        value={used}
        max={total}
        tone={LEVEL_TONE[pressureLevel(percent)]}
        label={t('general.sections.storage.dataDir')}
        className="[&_[data-slot=progress-track]]:h-3"
      />
    </div>
  )
}
