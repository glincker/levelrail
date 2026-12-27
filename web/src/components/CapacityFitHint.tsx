import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { formatBytes } from '../lib/format'
import { useFleetResourceUsage } from '../queries/fleetResourceUsage'
import { useNodeCapacity } from '../queries/nodeCapacity'
import { useNodeListOptional } from '../queries/nodes'
import { useUsageSummary } from '../queries/usageSummary'
import { builtInHostUsage, LOCAL_NODE_ID } from './nodes/localNodeRow'

const MIB = 1_048_576

interface Props {
  nodeId?: string
  dimension: 'memory' | 'cpu'
  /** The typed limit: MiB for memory, cores for CPU. */
  value: string
  onUseMax: (max: string) => void
}

/** Warns when a limit is above what the server has in total. Never blocks the save. */
export function CapacityFitHint(props: Readonly<Props>) {
  const { data: nodes } = useNodeListOptional()
  const node = nodes?.find((n) =>
    props.nodeId ? n.id === props.nodeId : n.is_local,
  )
  if (!(Number(props.value) > 0)) return null
  if (!node) {
    return !props.nodeId || props.nodeId === LOCAL_NODE_ID ? (
      <BuiltInHostFit {...props} />
    ) : null
  }
  return props.dimension === 'memory' ? (
    <MemoryFit {...props} id={node.id} name={node.name} />
  ) : node.is_local ? (
    <CpuFit {...props} name={node.name} />
  ) : null
}

function MemoryFit({
  id,
  name,
  value,
  onUseMax,
}: Readonly<Props & { id: string; name: string }>) {
  const { data } = useNodeCapacity(id)
  const total = data?.has_reading
    ? data.status.metrics.find((m) => m.name === 'memory')?.total
    : undefined
  if (!total || Number(value) * MIB <= total) return null
  return (
    <Warning
      kind="memory"
      node={name}
      total={formatBytes(total)}
      onUse={() => {
        onUseMax(String(Math.floor(total / MIB)))
      }}
    />
  )
}

// A single-server install has no node row, so its totals come from the usage feed.
function BuiltInHostFit({ dimension, value, onUseMax }: Readonly<Props>) {
  const host = builtInHostUsage(useFleetResourceUsage().data?.nodes ?? [])
  if (!host) return null
  const name = host.name || host.node_id
  if (dimension === 'cpu') {
    return <CpuFit {...{ dimension, value, onUseMax, name }} />
  }
  const total = host.memory_total_bytes
  if (!total || Number(value) * MIB <= total) return null
  return (
    <Warning
      kind="memory"
      node={name}
      total={formatBytes(total)}
      onUse={() => {
        onUseMax(String(Math.floor(total / MIB)))
      }}
    />
  )
}

// Only the local server reports a core count.
function CpuFit({ name, value, onUseMax }: Readonly<Props & { name: string }>) {
  const cores = useUsageSummary().data?.local_cpu_cores
  if (!cores || Number(value) <= cores) return null
  return (
    <Warning
      kind="cpu"
      node={name}
      total={String(cores)}
      onUse={() => {
        onUseMax(String(cores))
      }}
    />
  )
}

function Warning({
  kind,
  node,
  total,
  onUse,
}: Readonly<{
  kind: 'memory' | 'cpu'
  node: string
  total: string
  onUse: () => void
}>) {
  const { t } = useTranslation('resources', {
    keyPrefix: 'capacityFit',
    useSuspense: false,
  })
  return (
    <div
      role="status"
      className="flex flex-wrap items-center gap-2 text-xs text-tone-warning"
    >
      <span>{t(kind, { node, total })}</span>
      <Button type="button" variant="outline" size="xs" onClick={onUse}>
        {t('useMax')}
      </Button>
    </div>
  )
}

// ref: 51ee02c5a5a4
