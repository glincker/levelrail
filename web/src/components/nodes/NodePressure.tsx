import { useTranslation } from 'react-i18next'
import { Progress } from '@/components/ui/progress'
import { TONE } from '@/components/kit/tone'
import { useNow } from '../../hooks/useNow'
import type { NodeResource } from '../../types/nodeDetail'
import type { NodeResourceUsage } from '../../types/fleetResourceUsage'
import {
  diskPercent,
  heartbeatAgeSeconds,
  isHeartbeatStale,
  memoryPercent,
  pressureLevel,
  type PressureLevel,
} from './pressureLevels'

// Ages are in seconds, so a 5 s tick keeps the label honest without churn.
const HEARTBEAT_TICK_MS = 5000

const BAR_TONE: Record<PressureLevel, string> = {
  ok: '',
  warn: '[&_[data-slot=progress-indicator]]:bg-warning',
  critical: '[&_[data-slot=progress-indicator]]:bg-destructive',
}

const TEXT_TONE: Record<PressureLevel, string> = {
  ok: 'text-muted-foreground',
  warn: TONE.warning.text,
  critical: TONE.danger.text,
}

function PressureBar({
  label,
  percent,
}: {
  label: string
  percent: number | null
}) {
  const level = percent === null ? 'ok' : pressureLevel(percent)
  return (
    <div className="flex min-w-0 items-center gap-2 text-xs">
      <span className="w-14 shrink-0 whitespace-nowrap text-muted-foreground">
        {label}
      </span>
      <Progress
        value={Math.min(percent ?? 0, 100)}
        aria-label={label}
        className={`h-1.5 min-w-10 flex-1 ${BAR_TONE[level]}`}
      />
      <span
        className={`w-9 shrink-0 text-right font-medium tabular-nums ${TEXT_TONE[level]}`}
      >
        {percent === null ? '-' : `${Math.round(percent)}%`}
      </span>
    </div>
  )
}

function HeartbeatAge({ node, nowMs }: { node: NodeResource; nowMs: number }) {
  const { t } = useTranslation('nodePressure')
  const age = heartbeatAgeSeconds(node.last_seen_at, nowMs)
  const stale = isHeartbeatStale(age)
  let text = t('pressure.never')
  if (age !== null) {
    if (age < 60) text = t('pressure.secondsAgo', { count: age })
    else if (age < 3600)
      text = t('pressure.minutesAgo', { count: Math.floor(age / 60) })
    else text = t('pressure.hoursAgo', { count: Math.floor(age / 3600) })
  }
  return (
    <div className="flex min-w-0 items-center gap-2 text-xs">
      <span className="w-14 shrink-0 whitespace-nowrap text-muted-foreground">
        {t('pressure.heartbeat')}
      </span>
      <span
        className={stale ? TONE.danger.text : 'text-muted-foreground'}
        data-stale={stale ? 'true' : 'false'}
      >
        {text}
      </span>
    </div>
  )
}

export function NodePressure({
  node,
  usage,
  nowMs: nowOverride,
  showHeartbeat = true,
  showCpu = false,
}: {
  node: NodeResource
  usage?: NodeResourceUsage
  nowMs?: number
  showHeartbeat?: boolean
  showCpu?: boolean
}) {
  const { t } = useTranslation('nodePressure')
  const tick = useNow(HEARTBEAT_TICK_MS)
  const nowMs = nowOverride ?? tick
  return (
    <div className="grid min-w-0 gap-1.5">
      {showCpu ? (
        <PressureBar
          label={t('pressure.cpu')}
          percent={usage?.cpu_percent ?? null}
        />
      ) : null}
      <PressureBar label={t('pressure.disk')} percent={diskPercent(usage)} />
      <PressureBar
        label={t('pressure.memory')}
        percent={memoryPercent(usage)}
      />
      {showHeartbeat ? <HeartbeatAge node={node} nowMs={nowMs} /> : null}
    </div>
  )
}

// ref: 02828c396709
