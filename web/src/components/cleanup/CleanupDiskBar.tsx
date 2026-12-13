import '@/styles/cleanupMotion.css'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import type { Tone } from '../kit/tone'
import { StatusPill } from '../kit/StatusPill'
import { formatSize } from '../../lib/format'
import { DISK_STATE_TONE, type CleanupDisk } from '../../lib/cleanupDisk'

const FILL: Record<Tone, string> = {
  neutral: 'fill-tone-neutral-solid',
  success: 'fill-tone-success-solid',
  warning: 'fill-tone-warning-solid',
  danger: 'fill-tone-danger-solid',
  info: 'fill-tone-info-solid',
  accent: 'fill-tone-accent-solid',
}

/** Used and free bar with the low-disk threshold marked, plus a one line state. */
export function CleanupDiskBar({
  disk,
  lowFreePercent,
}: {
  disk: CleanupDisk
  lowFreePercent: number
}) {
  const { t } = useTranslation('cleanup')
  const tone = DISK_STATE_TONE[disk.state]
  const free = Math.round(100 - disk.usedPercent)
  return (
    <section
      aria-label={t('disk.title')}
      className="space-y-3 rounded-lg border border-border bg-card p-4 sm:p-5"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <p className="text-sm font-medium text-muted-foreground">
            {t('disk.title')}
          </p>
          <p className="text-2xl font-semibold tracking-tight text-foreground tabular-nums">
            {t('disk.used', {
              used: formatSize(disk.usedBytes),
              total: formatSize(disk.totalBytes),
            })}
          </p>
        </div>
        <StatusPill
          tone={tone}
          size="md"
          label={t(`disk.state.${disk.state}`)}
        />
      </div>
      <div className="space-y-1.5">
        <svg
          role="img"
          aria-label={t('disk.barLabel', {
            used: Math.round(disk.usedPercent),
            free,
          })}
          viewBox="0 0 100 1"
          preserveAspectRatio="none"
          className="block h-3 w-full overflow-hidden rounded-full bg-muted"
        >
          <rect
            x={0}
            y={0}
            width={Math.min(100, Math.max(disk.usedPercent, 0.5))}
            height={1}
            className={cn('cleanup-grow', FILL[tone])}
          />
          <rect
            x={disk.thresholdUsedPercent - 0.3}
            y={0}
            width={0.6}
            height={1}
            data-testid="disk-threshold-marker"
            data-percent={disk.thresholdUsedPercent}
            className="fill-foreground"
          />
        </svg>
        <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <span aria-hidden="true" className="h-3 w-0.5 bg-foreground" />
          {t('disk.marker', { percent: lowFreePercent })}
        </p>
      </div>
      <p className="text-sm text-muted-foreground">
        {t(`disk.line.${disk.state}`, {
          free: formatSize(disk.freeBytes),
          percent: free,
          threshold: lowFreePercent,
        })}
      </p>
    </section>
  )
}

// ref: 391788d645f6
