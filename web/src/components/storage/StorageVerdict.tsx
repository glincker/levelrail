import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { sizeLabel } from '../images/imageFormat'

export type DiskHealth = 'healthy' | 'low' | 'critical'

const HEALTH_TONE: Record<DiskHealth, string> = {
  healthy: 'text-tone-success-fg',
  low: 'text-tone-warning-fg',
  critical: 'text-tone-danger-fg',
}

export interface StorageVerdictProps {
  freeBytes: number
  totalBytes: number
  health: DiskHealth
  /** Bytes the janitor stages mark safe to remove. */
  safeReclaimableBytes: number
  /** Rendered only when a number: no history means no forecast. */
  forecastDays?: number | null
  /** Latest fill date: omit for no range, null when the disk may never fill. */
  forecastLatestDays?: number | null
  /** Primary action slot, e.g. the Review cleanup button. */
  action?: ReactNode
}

/** StorageVerdict answers "am I safe" in one sentence, with color only on the health word. */
export function StorageVerdict({
  freeBytes,
  totalBytes,
  health,
  safeReclaimableBytes,
  forecastDays,
  forecastLatestDays,
  action,
}: StorageVerdictProps) {
  const { t } = useTranslation('storage')
  const days =
    typeof forecastDays === 'number' ? Math.round(forecastDays) : null
  let forecastText = ''
  if (days !== null) {
    const latest =
      typeof forecastLatestDays === 'number'
        ? Math.round(forecastLatestDays)
        : forecastLatestDays
    if (latest === null) {
      forecastText = t('verdict.forecastAtLeast', { count: days })
    } else if (latest !== undefined && latest !== days) {
      forecastText = t('verdict.forecastRange', {
        soonest: days,
        count: latest,
      })
    } else {
      forecastText = t('verdict.forecast', { count: days })
    }
  }
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p className="text-base text-foreground">
        {t('verdict.space', {
          free: sizeLabel(freeBytes),
          total: sizeLabel(totalBytes),
        })}{' '}
        <span className={cn('font-medium', HEALTH_TONE[health])}>
          {t(`verdict.health.${health}`)}
        </span>
        {'. '}
        {safeReclaimableBytes > 0
          ? t('verdict.safe', { size: sizeLabel(safeReclaimableBytes) })
          : t('verdict.nothingSafe')}
        {forecastText ? ` ${forecastText}` : null}
      </p>
      {action}
    </div>
  )
}
