import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  useCancelNodeMove,
  useNodeMove,
  useStartNodeMove,
} from '../../../queries/nodeMoves'
import type { NodeMove } from '../../../types/nodeMoves'
import { MoveFailedActions } from '../../MoveFailedActions'
import { MoveStatusBadge, NodeMoveSteps } from '../../nodes/NodeMoveSteps'
import { canCancelMove, wasCancelled } from './moveState'

export function MoveOutcomeBadge({ move }: { move: NodeMove }) {
  const t = useUntypedNamespaceT('canvas')
  return wasCancelled(move) ? (
    <Badge variant="muted">{t('zones.follow.cancelled')}</Badge>
  ) : (
    <MoveStatusBadge status={move.status} />
  )
}

// Toasts once when a move seen running ends. Lives outside the workload row,
// which remounts on another server card when the move succeeds.
export function MoveToast({ moveId }: { moveId: string }) {
  const t = useUntypedNamespaceT('canvas')
  const { t: tm } = useTranslation('nodeMove')
  const { data } = useNodeMove(moveId)
  const wasRunning = useRef(false)
  useEffect(() => {
    if (!data) return
    if (data.status === 'running') {
      wasRunning.current = true
      return
    }
    if (!wasRunning.current) return
    wasRunning.current = false
    const name = data.resource
    if (data.status === 'succeeded') {
      toast.add({ title: tm('move.toastSucceeded', { name }), type: 'success' })
    } else if (wasCancelled(data)) {
      toast.add({
        title: t('zones.follow.toastCancelled', { name }),
        type: 'info',
      })
    } else {
      toast.add({
        title: t(`zones.follow.toast.${data.status}`, { name }),
        type: 'error',
      })
    }
  }, [data, t, tm])
  return null
}

// Live step trail of one move on its workload row, kept until dismissed once it ends.
export function MoveProgress({
  moveId,
  name,
  onDismiss,
}: {
  moveId: string
  name: string
  onDismiss: () => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const { t: tm } = useTranslation('nodeMove')
  // A retry from here is a new move, followed in place of the failed one.
  const [retried, setRetried] = useState<{ from: string; id: string } | null>(
    null,
  )
  const shownId = retried?.from === moveId ? retried.id : moveId
  const move = useNodeMove(shownId)
  const cancel = useCancelNodeMove(shownId)
  const data = move.data
  const retry = useStartNodeMove(data?.kind ?? 'app', data?.resource ?? name)
  if (!data) {
    return (
      <p role="status" className="text-xs text-muted-foreground">
        {move.error?.message ?? tm('move.moving')}
      </p>
    )
  }
  const running = data.status === 'running'
  const cancelled = wasCancelled(data)
  const failed =
    !cancelled && (data.status === 'failed' || data.status === 'rolled_back')
  const cancelling = running && (data.cancel_requested || cancel.isPending)
  return (
    <div className="space-y-1.5 text-xs">
      <div role="status" className="flex flex-wrap items-center gap-2">
        <MoveOutcomeBadge move={data} />
        {running && (canCancelMove(data) || cancelling) ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="ml-auto"
            disabled={cancelling}
            aria-label={t('zones.follow.cancelNamed', { name })}
            onClick={() => cancel.mutate()}
          >
            {t(cancelling ? 'zones.follow.cancelling' : 'zones.follow.cancel')}
          </Button>
        ) : null}
        {running ? null : (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="ml-auto"
            onClick={onDismiss}
          >
            {tm('move.close')}
          </Button>
        )}
      </div>
      {running ? (
        <NodeMoveSteps move={data} />
      ) : data.steps.length > 0 ? (
        <details>
          <summary className="cursor-pointer text-muted-foreground">
            {t('zones.follow.steps')}
          </summary>
          <div className="pt-1">
            <NodeMoveSteps move={data} />
          </div>
        </details>
      ) : null}
      {cancel.error ? (
        <p role="alert" className="break-words text-destructive">
          {cancel.error.message}
        </p>
      ) : null}
      {move.error ? (
        <p className="break-words text-destructive">{move.error.message}</p>
      ) : null}
      {cancelled ? (
        <p className="text-muted-foreground">
          {t('zones.follow.cancelledHint', { name })}
        </p>
      ) : null}
      {failed ? (
        <>
          <p className="break-words text-destructive">
            {data.error || tm('move.failedFallback')}
          </p>
          <p className="text-muted-foreground">
            {data.status === 'rolled_back'
              ? tm('move.rolledBackHint', { name })
              : tm('move.failedHint')}
          </p>
          <MoveFailedActions
            move={data}
            retrying={retry.isPending}
            onRetry={() =>
              retry.mutate(data.to_node_id, {
                onSuccess: (m) => setRetried({ from: moveId, id: m.id }),
              })
            }
          />
          {retry.error ? (
            <p role="alert" className="break-words text-destructive">
              {retry.error.message}
            </p>
          ) : null}
        </>
      ) : null}
    </div>
  )
}

// ref: 1bbac2983e4c
