import { WakeButton } from '@/components/nodes/WakeButton'
import { useAbilities } from '@/hooks/useAbilities'
import { useNodeListOptional } from '@/queries/nodes'

export function WakeNodeAction({ nodeId }: { nodeId: string }) {
  const { can } = useAbilities()
  // The wake routes are root only, so nothing is asked for anyone else.
  if (!can('root')) return null
  return <Wake nodeId={nodeId} />
}

function Wake({ nodeId }: { nodeId: string }) {
  const node = useNodeListOptional().data?.find((n) => n.id === nodeId)
  return node ? <WakeButton node={node} /> : null
}

// ref: bbfc5ed06a5f
