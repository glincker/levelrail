import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { useNodeMove } from '../../../queries/nodeMoves'
import { MoveStatusBadge } from '../../nodes/NodeMoveSteps'

// Live phase of one move on its workload row, kept until dismissed once it ends.
export function MoveProgress({
  moveId,
  name,
  onDismiss,
}: {
  moveId: string
  name: string
  onDismiss: () => void
}) {
  const { t } = useTranslation('nodeMove')
  const { t: tn } = useTranslation('nodes')
  const move = useNodeMove(moveId)
  const data = move.data
  if (!data) {
    return (
      <p role="status" className="text-xs text-muted-foreground">
        {move.error?.message ?? t('move.moving')}
      </p>
    )
  }
  const running = data.status === 'running'
  const failed = data.status === 'failed' || data.status === 'rolled_back'
  return (
    <div role="status" className="space-y-1 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <MoveStatusBadge status={data.status} />
        {running ? (
          <span className="flex items-center gap-1.5 text-muted-foreground">
            <LevelrailLoader size="row" decorative />
            {tn(`phase.${data.phase}`)}
          </span>
        ) : (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="ml-auto"
            onClick={onDismiss}
          >
            {t('move.close')}
          </Button>
        )}
      </div>
      {move.error ? (
        <p className="break-words text-destructive">{move.error.message}</p>
      ) : null}
      {failed ? (
        <>
          <p className="break-words text-destructive">
            {data.error || t('move.failedFallback')}
          </p>
          <p className="text-muted-foreground">
            {data.status === 'rolled_back'
              ? t('move.rolledBackHint', { name })
              : t('move.failedHint')}
          </p>
        </>
      ) : null}
    </div>
  )
}

// ref: 1bbac2983e4c
