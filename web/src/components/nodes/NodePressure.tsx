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

// Sub 1% values keep a decimal so a real load never reads as 0%.
function formatPercent(percent: number): string {
  return percent > 0 && percent < 1
    ? `${percent.toFixed(1)}%`
    : `${Math.round(percent)}%`
}

function PressureBar({
  label,
  percent,
}: {
  label: string
  percent: number | null
}) {
  const level = percent === null ? 'ok' : pressureLevel(percent)
  const text = percent === null ? '-' : formatPercent(percent)
  const { t } = useTranslation('nodePressure')
  return (
    <div className="col-span-3 grid min-w-0 grid-cols-subgrid items-center text-xs">
      <span className="whitespace-nowrap text-muted-foreground">{label}</span>
      <Progress
        value={percent === null ? null : Math.min(percent, 100)}
        aria-label={label}
        aria-valuetext={percent === null ? t('pressure.unknown') : text}
        className={`h-1.5 min-w-10 [&_[data-slot=progress-track]]:h-1.5 ${BAR_TONE[level]}`}
      />
      <span
        className={`text-right font-medium tabular-nums ${TEXT_TONE[level]}`}
      >
        {text}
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
    <div className="col-span-3 grid min-w-0 grid-cols-subgrid items-center text-xs">
      <span className="whitespace-nowrap text-muted-foreground">
        {t('pressure.heartbeat')}
      </span>
      <span
        className={`col-span-2 ${stale ? TONE.danger.text : 'text-muted-foreground'}`}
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
    <div className="grid min-w-0 grid-cols-[auto_minmax(2.5rem,1fr)_auto] gap-x-2 gap-y-1.5">
      {showCpu ? (
        <PressureBar
          label={t('pressure.cpu')}
          percent={usage?.host_cpu_busy_percent ?? null}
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
