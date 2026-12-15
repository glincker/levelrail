import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { TrashGlassIcon, RotateCcwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type { ProjectTopologyNode } from '../../types/projectTopology'

// Only applied apps and databases can be queued for removal; draft nodes are undone from the change bar.
const canRemoveNode = (node: ProjectTopologyNode) =>
  !node.draft && (node.kind === 'app' || node.kind === 'database')

export function CanvasNodeRemove({
  node,
  onRemove,
  onUndo,
  className,
}: {
  node: ProjectTopologyNode
  onRemove: (node: ProjectTopologyNode) => void
  onUndo: (node: ProjectTopologyNode) => void
  className?: string
}) {
  const t = useUntypedNamespaceT('canvas')
  if (!canRemoveNode(node)) return null
  const undo = node.removed === true
  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      className={className}
      aria-label={t(undo ? 'removed.undoLabel' : 'removed.removeLabel', {
        name: node.label,
      })}
      onClick={() => (undo ? onUndo(node) : onRemove(node))}
    >
      {undo ? (
        <RotateCcwGlassIcon className="size-4" aria-hidden="true" />
      ) : (
        <TrashGlassIcon className="size-4" aria-hidden="true" />
      )}
      {t(undo ? 'removed.undo' : 'removed.remove')}
    </Button>
  )
}

// ref: 74d90fd30a00
