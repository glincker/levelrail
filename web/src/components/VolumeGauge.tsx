import { useTranslation } from 'react-i18next'
import { Link, useRouter } from '@tanstack/react-router'
import { FillBar, type Tone } from '@/components/kit'
import { TONE } from '@/components/kit/tone'
import { formatBytes } from '../lib/format'
import type { VolumeUsage } from '../queries/volumeUsage'
import { pressureLevel, type PressureLevel } from './nodes/pressureLevels'

const LEVEL_TONE: Record<PressureLevel, Tone> = {
  ok: 'success',
  warn: 'warning',
  critical: 'danger',
}

// Reuses the node pressure steps so a volume and its disk warn at the same point.
export function VolumeGauge({
  usage,
  name,
}: {
  usage: VolumeUsage | undefined
  name: string
}) {
  const { t } = useTranslation('appFiles')
  if (!usage) return null
  if (usage.status === 'unmeasured' || usage.percent === undefined) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('volumes.gauge.unmeasured')}
      </p>
    )
  }
  const level = pressureLevel(usage.percent)
  const tone = LEVEL_TONE[level]
  const percent = Math.round(usage.percent)
  return (
    <div className="space-y-1" data-level={level}>
      <FillBar
        value={usage.percent}
        tone={tone}
        label={t('volumes.gauge.barLabel', { name })}
      />
      <p className="flex flex-wrap gap-x-3 text-xs text-muted-foreground tabular-nums">
        {usage.used_bytes !== undefined ? (
          <span>
            {t('volumes.gauge.used', { size: formatBytes(usage.used_bytes) })}
          </span>
        ) : null}
        <span>
          {t(
            usage.budget_bytes
              ? 'volumes.gauge.ofBudget'
              : 'volumes.gauge.ofDisk',
            { percent },
          )}
        </span>
        {level !== 'ok' ? (
          <span className={TONE[tone].text}>{t(`volumes.gauge.${level}`)}</span>
        ) : null}
        {usage.status === 'stale' ? (
          <span>{t('volumes.gauge.stale')}</span>
        ) : null}
      </p>
      {level !== 'ok' ? <FullVolumeActions /> : null}
    </div>
  )
}

function FullVolumeActions() {
  const { t } = useTranslation(['cleanup', 'backups'])
  const router = useRouter({ warn: false })
  return (
    <p className="flex flex-wrap gap-x-3 text-xs">
      {router ? (
        <Link to="/storage" className="font-medium underline">
          {t('pressure.seeUsage', { ns: 'cleanup' })}
        </Link>
      ) : null}
      <a href="#volume-grow" className="font-medium underline">
        {t('volumeGrow.title', { ns: 'backups' })}
      </a>
    </p>
  )
}

// ref: 6889d767a922
