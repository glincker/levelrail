import { Alert, AlertDescription } from '@/components/ui/alert'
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
import { NodeMoveSteps } from '../../nodes/NodeMoveSteps'
import { MoveOutcomeBadge } from './MoveProgress'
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
  const history = useNodeMoveHistory()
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
                </li>
              ))}
            </ul>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}

// ref: 47371beac257
