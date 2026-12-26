import { useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useIsRoot } from '../../hooks/useIsRoot'
import { nodeMoveKeys, useCancelNodeMove } from '../../queries/nodeMoves'
import type { NodeMove } from '../../types/nodeMoves'
import { canCancelMove } from '../canvas/zones/moveState'

// Stops one running move while the server still allows it.
export function CancelMoveButton({ move }: Readonly<{ move: NodeMove }>) {
  const t = useUntypedNamespaceT('canvas')
  const isRoot = useIsRoot()
  const queryClient = useQueryClient()
  const cancel = useCancelNodeMove(move.id)
  const requested =
    move.status === 'running' && (move.cancel_requested || cancel.isPending)
  if (!isRoot || (!canCancelMove(move) && !requested)) return null

  return (
    <span className="flex flex-wrap items-center justify-end gap-2">
      {cancel.error ? (
        <span role="alert" className="text-xs text-destructive">
          {cancel.error.message}
        </span>
      ) : null}
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={requested}
        aria-label={t('zones.follow.cancelNamed', { name: move.resource })}
        onClick={() => {
          cancel.mutate(undefined, {
            onSettled: () => {
              void queryClient.invalidateQueries({
                queryKey: nodeMoveKeys.drains(move.from_node_id),
              })
            },
          })
        }}
      >
        {t(requested ? 'zones.follow.cancelling' : 'zones.follow.cancel')}
      </Button>
    </span>
  )
}

// ref: 681e2d3dc805
