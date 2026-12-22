import { useTranslation } from 'react-i18next'
import { formatCpuPercent } from '../lib/cpuAlerts'
import type { NodeResourceUsage } from '../types/fleetResourceUsage'
import { formatBytes } from '../lib/format'
import { Progress } from '@/components/ui/progress'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Three small cells the node list's grid renders side by side (CPU,
// Memory, Disk), all reading one shared NodeResourceUsage row so
// routes/nodes/index.tsx only has to look the row up once per node. Kept
// as one file rather than three since none is useful without the others
// and they share UsageBar below.

// UsageBar is deliberately not color-thresholded (amber/destructive):
// this component has no access to this project's real alert thresholds
// (internal/alerting, env-var configurable per the "no hardcoded
// thresholds" rule), and inventing a second, UI-only threshold here
// would drift from whatever the operator actually configured. The
// node detail page's alert_status badge is the place that reflects real
// threshold state; this bar is a plain visual proportion only.
function UsageBar({ value }: { value: number }) {
  return <Progress value={Math.min(value, 100)} />
}

// CPUPercent sums every placed container's cpu_percent, not a read against
// core count, so the bar is a plain proportion capped at 100.
export function HostCPULine({
  usage,
  stealOnly = false,
}: {
  usage?: NodeResourceUsage
  stealOnly?: boolean
}) {
  const { t } = useTranslation('nodes')
  const show = (v?: number) => formatCpuPercent(v) ?? t('cpu.unknown')
  // Some platforms never report steal, so a lone "Unknown" would be noise.
  if (stealOnly && usage?.host_cpu_steal_percent === undefined) return null
  return (
    <span
      className="block text-xs text-pretty text-muted-foreground tabular-nums"
      title={t('cpu.stealExplain')}
    >
      {stealOnly
        ? t('cpu.stealLine', { steal: show(usage?.host_cpu_steal_percent) })
        : t('cpu.hostLine', {
            busy: show(usage?.host_cpu_busy_percent),
            steal: show(usage?.host_cpu_steal_percent),
          })}
    </span>
  )
}

export function NodeCPUCell({ usage }: { usage?: NodeResourceUsage }) {
  if (usage?.cpu_percent === undefined) {
    return <HostCPULine usage={usage} />
  }
  return (
    <div className="min-w-0 space-y-1">
      <HostCPULine usage={usage} />
      <span className="block truncate text-xs text-muted-foreground tabular-nums">
        CPU {formatCpuPercent(usage.cpu_percent)}
      </span>
      <UsageBar value={usage.cpu_percent} />
    </div>
  )
}

export function NodeMemoryCell({ usage }: { usage?: NodeResourceUsage }) {
  if (!usage || usage.memory_usage_bytes === undefined) {
    return <span className="text-xs text-muted-foreground">-</span>
  }
  if (usage.memory_total_bytes === undefined || usage.memory_total_bytes <= 0) {
    return (
      <TruncatedText
        as="span"
        text={formatBytes(usage.memory_usage_bytes)}
        className="truncate text-xs text-muted-foreground tabular-nums"
      />
    )
  }
  const pct = (usage.memory_usage_bytes / usage.memory_total_bytes) * 100
  return (
    <div className="min-w-0 space-y-1">
      <span className="block truncate text-xs text-muted-foreground tabular-nums">
        {formatBytes(usage.memory_usage_bytes)} /{' '}
        {formatBytes(usage.memory_total_bytes)}
      </span>
      <UsageBar value={pct} />
    </div>
  )
}

export function NodeDiskCell({ usage }: { usage?: NodeResourceUsage }) {
  if (
    !usage ||
    usage.disk_used_bytes === undefined ||
    usage.disk_total_bytes === undefined ||
    usage.disk_total_bytes <= 0
  ) {
    return <span className="text-xs text-muted-foreground">-</span>
  }
  const pct = (usage.disk_used_bytes / usage.disk_total_bytes) * 100
  return (
    <div className="min-w-0 space-y-1">
      <span className="block truncate text-xs text-muted-foreground tabular-nums">
        {formatBytes(usage.disk_used_bytes)} /{' '}
        {formatBytes(usage.disk_total_bytes)}
      </span>
      <UsageBar value={pct} />
    </div>
  )
}
