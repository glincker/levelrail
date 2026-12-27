import { useMutation } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useSetAppNode, useStartApp } from '../queries/apps'
import { useSetDatabaseNode, useStartDatabase } from '../queries/databases'
import type { NodeMove } from '../types/nodeMoves'

// The two ways out of a failed move: run it again, or bring the old copy back up.
export function MoveFailedActions({
  move,
  onRetry,
  retrying,
}: {
  move: NodeMove
  onRetry: () => void
  retrying: boolean
}) {
  const t = useUntypedNamespaceT('liftMove')
  const setApp = useSetAppNode()
  const setDatabase = useSetDatabaseNode()
  const startApp = useStartApp()
  const startDatabase = useStartDatabase()

  const startOld = useMutation({
    meta: { errorToast: false },
    mutationFn: async () => {
      const app = move.kind === 'app'
      // A rolled back move already points at the old server.
      if (move.status === 'failed') {
        const target = { name: move.resource, nodeId: move.from_node_id }
        await (app ? setApp : setDatabase).mutateAsync(target)
      }
      await (app ? startApp : startDatabase).mutateAsync(move.resource)
    },
  })

  return (
    <div className="space-y-2">
      <p className="text-sm text-muted-foreground">{t('dataKept')}</p>
      <div className="flex flex-wrap gap-2">
        <Button type="button" size="sm" disabled={retrying} onClick={onRetry}>
          {t('retry')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={startOld.isPending || startOld.isSuccess}
          onClick={() => startOld.mutate()}
        >
          {t('startOld')}
        </Button>
      </div>
      {startOld.isSuccess ? (
        <p role="status" className="text-sm">
          {t('startedOld')}
        </p>
      ) : null}
      {startOld.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('startFailed', { reason: startOld.error.message })}
        </p>
      ) : null}
    </div>
  )
}

// ref: 6e2ce0fdd139
