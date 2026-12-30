import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Progress } from '@/components/ui/progress'
import type { NodeDrain, NodeDrainStatus } from '../../types/nodeMoves'
import { CancelMoveButton } from './CancelMoveButton'
import { MoveStatusBadge } from './NodeMoveSteps'
import { useNodeNames } from './useNodeNames'
import { VirtualRows } from './VirtualRows'

const DRAIN_VARIANT: Record<
  NodeDrainStatus,
  'muted' | 'success' | 'warning' | 'destructive'
> = {
  running: 'muted',
  succeeded: 'success',
  partial: 'warning',
  failed: 'destructive',
}

export function DrainStatusBadge({ status }: { status: NodeDrainStatus }) {
  const { t } = useTranslation('nodes')
  return (
    <Badge variant={DRAIN_VARIANT[status]}>{t(`drain.status.${status}`)}</Badge>
  )
}

// The page where a blocked item is fixed; unknown kinds stay plain text.
function BlockedName({ kind, name }: { kind: string; name: string }) {
  const className = 'underline underline-offset-2 hover:text-primary'
  switch (kind) {
    case 'app':
      return (
        <Link to="/apps/$name" params={{ name }} className={className}>
          {name}
        </Link>
      )
    case 'database':
    case 'database_copy':
      return (
        <Link to="/databases/$name" params={{ name }} className={className}>
          {name}
        </Link>
      )
    case 'model':
      return (
        <Link
          to="/models/$name"
          params={{ name }}
          search={{ tab: 'overview' }}
          className={className}
        >
          {name}
        </Link>
      )
    default:
      return <>{name}</>
  }
}

// Body of one drain: error, blocked items and every move with its phase.
export function NodeDrainProgress({ drain }: { drain: NodeDrain }) {
  const { t } = useTranslation('nodes')
  const nodeName = useNodeNames()
  const nothingToMove =
    drain.moves.length === 0 &&
    drain.blocked.length === 0 &&
    drain.status === 'succeeded'

  return (
    <div className="space-y-3">
      {drain.error ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertTitle>{t('drain.errorTitle')}</AlertTitle>
          <AlertDescription>
            <p>{drain.error}</p>
            <p>{t('drain.failedHint')}</p>
          </AlertDescription>
        </Alert>
      ) : null}

      {drain.status === 'partial' ? (
        <Alert>
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertTitle>{t('drain.partialTitle')}</AlertTitle>
          <AlertDescription>
            <p>{t('drain.partialHint')}</p>
          </AlertDescription>
        </Alert>
      ) : null}

      {drain.progress && drain.progress.total > 0 ? (
        <div className="space-y-1">
          <Progress value={drain.progress.percent} />
          <p className="text-xs text-muted-foreground">
            {t('drain.progress.summary', {
              done: drain.progress.succeeded,
              total: drain.progress.total,
              failed: drain.progress.failed + drain.progress.rolled_back,
            })}
            {drain.progress.eta_seconds
              ? ` ${t('drain.progress.eta', { seconds: drain.progress.eta_seconds })}`
              : ''}
          </p>
          {drain.progress.state === 'stalled' ? (
            <p className="text-xs text-tone-warning">
              {t('drain.progress.stalled')}
            </p>
          ) : null}
        </div>
      ) : null}

      {nothingToMove ? (
        <p className="text-sm text-muted-foreground">{t('drain.emptyDone')}</p>
      ) : null}

      {drain.blocked.length > 0 ? (
        <div>
          <p className="mb-1 text-[13px] font-medium text-muted-foreground">
            {t('drain.blockedTitle')}
          </p>
          <ul className="space-y-0.5 text-sm">
            {drain.blocked.map((b) => (
              <li key={`${b.kind}-${b.name}`} className="text-xs">
                <span className="font-mono">
                  {b.kind} <BlockedName kind={b.kind} name={b.name} />
                </span>
                <span className="text-muted-foreground">: {b.reason}</span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      {drain.moves.length > 0 ? (
        <div>
          <p className="mb-1 text-[13px] font-medium text-muted-foreground">
            {t('drain.movesTitle')}
          </p>
          <VirtualRows
            items={drain.moves}
            rowKey={(m) => m.id}
            estimateSize={56}
            renderRow={(m) => (
              <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                <div className="min-w-0">
                  <p className="font-mono text-xs break-all text-foreground">
                    {m.kind} {m.resource}
                  </p>
                  <p className="text-xs break-words text-muted-foreground">
                    {nodeName(m.from_node_id)} {'>'} {nodeName(m.to_node_id)}
                    {m.status === 'running' ? `, ${t(`phase.${m.phase}`)}` : ''}
                  </p>
                  {m.error ? (
                    <p className="text-xs break-words text-destructive">
                      {m.error}
                    </p>
                  ) : null}
                </div>
                <span className="flex items-center gap-2">
                  <CancelMoveButton move={m} />
                  <MoveStatusBadge status={m.status} />
                </span>
              </div>
            )}
          />
        </div>
      ) : null}
    </div>
  )
}
