import { useNodeListOptional } from '../../queries/nodes'
import { useFleetResourceUsage } from '../../queries/fleetResourceUsage'
import { useNodeAllocations } from '../../queries/placementDecision'
import { toPlacementNode, type PlacementNode } from './placementPick'

export function usePlacementNodes(): readonly PlacementNode[] {
  const list = useNodeListOptional().data
  const usage = useFleetResourceUsage().data?.nodes
  const allocations = useNodeAllocations().data?.nodes
  return (list ?? []).map((n) =>
    toPlacementNode(
      n,
      usage?.find((u) => u.node_id === n.id),
      allocations?.find((a) => a.node_id === n.id),
    ),
  )
}
