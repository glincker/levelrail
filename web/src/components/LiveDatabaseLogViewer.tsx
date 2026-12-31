import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Link } from '@tanstack/react-router'
import { formatNumber } from '@/lib/formatDate'
import { useLogStream } from '../hooks/useLogStream'
import { buildLiveDatabaseLogStreamUrl } from '../queries/liveDatabaseLogs'
import type { ReconcileCondition } from '../types/deploy'
import { LogConnectionBadge } from './LogConnectionBadge'
import { LogTerminal } from './LogTerminal'

// Live-tailing terminal view for one managed database's container
// output: GET /api/v1/databases/{name}/logs/stream
// (internal/api/database_logs.go), the database-kind counterpart to
// LiveLogViewer.tsx. Same backfill-then-live handoff, same terminal body
// (LogTerminal, shared rather than re-implemented). Differs only in
// where the "no container running" hint links to: apps have a deploy
// history to troubleshoot against, a database has no deploys at all, so
// this points at the database's own Overview section (engine/version/
// node summary plus ConditionsPanel) instead.
export function LiveDatabaseLogViewer({
  databaseName,
  conditions,
}: {
  databaseName: string
  /** The database's current reconcile conditions (useDatabaseStatus), same
   *  "explain why an empty tail is empty" purpose LiveLogViewer's own
   *  conditions prop serves. */
  conditions?: ReconcileCondition[]
}) {
  const { t } = useTranslation('observability')
  const url = buildLiveDatabaseLogStreamUrl(databaseName)
  const { lines, connectionState, isPaused, pause, resume, retry } =
    useLogStream(url, { pauseWhenHidden: true })
  const problem =
    lines.length === 0
      ? conditions?.find((c) => c.Status === 'False')
      : undefined

  return (
    <div className="flex h-full flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-muted-foreground">
          {lines.length > 0
            ? t('databaseLogs.lines', { total: formatNumber(lines.length) })
            : t('databaseLogs.empty')}
        </p>
        <div className="flex items-center gap-2">
          {connectionState === 'error' ? (
            <Button type="button" size="xs" variant="outline" onClick={retry}>
              {t('liveLogs.reconnect')}
            </Button>
          ) : null}
          <LogConnectionBadge state={connectionState} />
        </div>
      </div>

      {problem ? (
        <Alert variant="warning" className="flex items-start gap-2.5">
          <TriangleAlertGlassIcon
            className="mt-0.5 size-6 shrink-0 text-tone-warning"
            aria-hidden="true"
          />
          <div className="min-w-0 flex-1 text-sm">
            <p className="font-medium">
              {t('databaseLogs.noContainer', { reason: problem.Reason })}
            </p>
            {problem.Message ? (
              <p className="mt-0.5 text-amber-800 dark:text-amber-300/90">
                {problem.Message}
              </p>
            ) : null}
            <Link
              to="/databases/$name/overview"
              params={{ name: databaseName }}
              className="mt-1.5 inline-block underline underline-offset-2"
            >
              {t('databaseLogs.troubleshoot')}
            </Link>
          </div>
        </Alert>
      ) : null}

      <LogTerminal
        resourceName={databaseName}
        lines={lines}
        isPaused={isPaused}
        pause={pause}
        resume={resume}
        heightClassName="h-[65vh]"
        emptyStateMessage={t('databaseLogs.empty')}
      />
    </div>
  )
}
