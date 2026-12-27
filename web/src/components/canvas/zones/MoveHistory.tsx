import { useState } from 'react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatAbsoluteTime } from '../../../lib/relativeTime'
import { useNodeMoveHistory } from '../../../queries/nodeMoves'
import type { NodeMove } from '../../../types/nodeMoves'
import { NodeMoveSteps } from '../../nodes/NodeMoveSteps'
import { MoveOutcomeBadge } from './MoveProgress'
import { MoveServerDialog } from './MoveServerDialog'
import { wasCancelled } from './moveState'
import type { ZoneServer } from './zoneModel'

// Past and running moves, newest first, as the server lists them.
export function MoveHistory({
  servers,
  onClose,
}: {
  servers: ZoneServer[]
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const tl = useUntypedNamespaceT('liftMove')
  const history = useNodeMoveHistory()
  const [retrying, setRetrying] = useState<NodeMove | null>(null)
  // Only a workload still on this map can be moved again from here.
  const workloadOf = (move: NodeMove) =>
    servers
      .flatMap((s) => s.workloads)
      .find((w) => w.kind === move.kind && w.name === move.resource)
  const canRetry = (move: NodeMove) =>
    (move.status === 'failed' || move.status === 'rolled_back') &&
    !wasCancelled(move) &&
    workloadOf(move) !== undefined
  const retryWorkload = retrying ? workloadOf(retrying) : undefined
  const retryTarget = servers.find(
    (s) =>
      s.id === retrying?.to_node_id ||
      (retrying?.to_node_id === '' && s.isLocal),
  )
  const serverName = (id: string) =>
    servers.find((s) => s.id === id)?.name || id || t('zones.thisServer')

  return (
    <Sheet
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <SheetContent>
        <SheetHeader>
          <SheetTitle>{t('zones.follow.historyTitle')}</SheetTitle>
          <SheetDescription>{t('zones.follow.historyHint')}</SheetDescription>
        </SheetHeader>
        <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">
          {history.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{history.error.message}</AlertDescription>
            </Alert>
          ) : !history.data ? (
            <p role="status" className="text-muted-foreground">
              {t('zones.follow.historyLoading')}
            </p>
          ) : history.data.length === 0 ? (
            <p className="text-muted-foreground">
              {t('zones.follow.historyEmpty')}
            </p>
          ) : (
            <ul className="divide-y divide-border">
              {history.data.map((move) => (
                <li key={move.id} className="space-y-1 py-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="min-w-0 break-words font-medium">
                      {move.resource}
                    </span>
                    <span className="ml-auto">
                      <MoveOutcomeBadge move={move} />
                    </span>
                  </div>
                  <p className="text-xs text-muted-foreground">
                    {t('zones.follow.route', {
                      from: serverName(move.from_node_id),
                      to: serverName(move.to_node_id),
                    })}
                    {', '}
                    <time dateTime={move.started_at}>
                      {formatAbsoluteTime(move.started_at)}
                    </time>
                  </p>
                  {move.steps.length > 0 ? (
                    <details className="text-xs">
                      <summary className="cursor-pointer text-muted-foreground">
                        {t('zones.follow.steps')}
                      </summary>
                      <div className="pt-1">
                        <NodeMoveSteps move={move} />
                      </div>
                    </details>
                  ) : null}
                  {canRetry(move) ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      aria-label={tl('retryNamed', { name: move.resource })}
                      onClick={() => setRetrying(move)}
                    >
                      {tl('retry')}
                    </Button>
                  ) : null}
                </li>
              ))}
            </ul>
          )}
        </div>
        {retryWorkload ? (
          <MoveServerDialog
            workload={retryWorkload}
            servers={servers}
            targetId={retryTarget?.id}
            onStarted={() => void history.refetch()}
            onClose={() => setRetrying(null)}
          />
        ) : null}
      </SheetContent>
    </Sheet>
  )
}

// ref: 47371beac257
