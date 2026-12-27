import { useTranslation } from 'react-i18next'
import { useNodeCapacityHint } from '../hooks/useNodeCapacityHint'
import { formatBytes } from '../lib/format'
import { formatCpuPercent } from '../lib/cpuAlerts'

// Renders next to the memory or CPU limit field in ResourceLimitsEditor
// and DatabaseResourceLimitsEditor: purely informational context on what
// the node is already using, never a cap. Renders nothing when the node
// is unassigned, unresolvable, or has no usable metric for this
// dimension, so it never implies a broken or misleading reading.
export function NodeCapacityHint({
  nodeId,
  dimension,
}: {
  nodeId?: string
  dimension: 'memory' | 'cpu'
}) {
  const { t } = useTranslation('resources', {
    keyPrefix: 'capacityHint',
    // An optional hint must never suspend the editor around it.
    useSuspense: false,
  })
  const hint = useNodeCapacityHint(nodeId)
  if (!hint) return null

  const value = dimension === 'memory' ? hint.memoryUsedBytes : hint.cpuPercent
  if (value === null) return null

  const formatted =
    dimension === 'memory' ? formatBytes(value) : formatCpuPercent(value)
  const values = { node: hint.nodeName, value: formatted }

  return (
    <p className="mt-1 text-xs text-muted-foreground">
      {hint.serviceCount > 0
        ? t(`${dimension}Across`, { ...values, count: hint.serviceCount })
        : t(dimension, values)}
    </p>
  )
}
