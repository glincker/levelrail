import { Suspense, lazy, useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import {
  isTerminalStatus,
  PIPELINE_RUNS_PAGE,
  usePipelineRuns,
  useRerunPipelineRun,
} from '../queries/pipelines'
import { formatDuration } from '../lib/pipelineStatus'
import { PipelineReportLink } from './PipelineReportLink'
import { PipelineStatusBadge } from './PipelineStatusBadge'
import { formatDateTime } from '@/lib/formatDate'
import { PipelineUpstream } from './PipelineUpstream'
import { TruncatedText } from '@/components/ui/TruncatedText'

const PipelineRunCompare = lazy(() =>
  import('./PipelineRunCompare').then((m) => ({
    default: m.PipelineRunCompare,
  })),
)

type RunFilter = 'all' | 'failed' | 'active'
const FILTERS: RunFilter[] = ['all', 'failed', 'active']

export function PipelineRunsTable({
  appName,
  pipeline,
}: {
  appName: string
  pipeline?: string
}) {
  const { t } = useTranslation('backups')
  const { t: tp } = useTranslation('pipelines')
  const [comparing, setComparing] = useState(false)
  const [filter, setFilter] = useState<RunFilter>('all')
  const rerun = useRerunPipelineRun(appName)
  const [limit, setLimit] = useState(PIPELINE_RUNS_PAGE)
  const { data, isLoading, isFetching, error } = usePipelineRuns(
    appName,
    pipeline,
    limit,
  )
  type Run = NonNullable<typeof data>[number]
  const columns = useMemo<ResponsiveColumn<Run>[]>(
    () => [
      {
        id: 'run',
        header: tp('runsTable.run'),
        primary: true,
        cell: (r) => (
          <Link
            to="/apps/$name/pipelines/runs/$runId"
            params={{ name: appName, runId: r.id }}
            className="font-medium text-foreground underline-offset-2 hover:underline"
          >
            {r.pipeline_name} #{r.number}
          </Link>
        ),
      },
      {
        id: 'status',
        header: tp('runsTable.status'),
        cell: (r) => <PipelineStatusBadge status={r.status} />,
      },
      {
        id: 'trigger',
        header: tp('runsTable.trigger'),
        priority: 2,
        cell: (r) => (
          <span className="text-xs text-muted-foreground">
            {r.upstream || r.alert ? (
              <PipelineUpstream run={r} />
            ) : (
              <>
                {r.trigger}
                {r.actor ? tp('runsTable.by', { actor: r.actor }) : ''}
              </>
            )}
          </span>
        ),
      },
      {
        id: 'ref',
        header: tp('runsTable.ref'),
        priority: 2,
        cell: (r) => (
          <TruncatedText
            as="span"
            text={r.ref ?? ''}
            className="block max-w-48 truncate font-mono text-xs text-muted-foreground"
          />
        ),
      },
      {
        id: 'started',
        header: tp('runsTable.started'),
        priority: 3,
        cell: (r) => (
          <span className="text-xs text-muted-foreground">
            {formatDateTime(new Date(r.created_at))}
          </span>
        ),
      },
      {
        id: 'duration',
        header: tp('runsTable.duration'),
        priority: 3,
        cell: (r) => (
          <span className="text-xs tabular-nums text-muted-foreground">
            {formatDuration(r.started_at, r.finished_at)}
          </span>
        ),
      },
      {
        id: 'forge',
        header: tp('runsTable.forge'),
        priority: 3,
        cell: (r) => (
          <span className="text-xs">
            <PipelineReportLink report={r.report} />
          </span>
        ),
      },
    ],
    [appName, tp],
  )
  if (isLoading) {
    return <TableSkeleton columnCount={7} rowCount={4} />
  }
  if (error) {
    return (
      <Alert variant="destructive">
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
        <AlertDescription>{error.message}</AlertDescription>
      </Alert>
    )
  }
  const runs = data ?? []
  if (runs.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">{tp('runsTable.empty')}</p>
    )
  }
  const canCompare = new Set(runs.map((r) => r.pipeline_id)).size < runs.length
  const shown = runs.filter((r) =>
    filter === 'failed'
      ? r.status === 'failed'
      : filter === 'active'
        ? !isTerminalStatus(r.status)
        : true,
  )
  return (
    <div className="space-y-3">
      {canCompare ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-expanded={comparing}
          onClick={() => setComparing((v) => !v)}
        >
          {comparing ? tp('compare.hide') : tp('compare.open')}
        </Button>
      ) : null}
      {comparing && canCompare ? (
        <Suspense fallback={<Skeleton className="h-16 w-full" />}>
          <PipelineRunCompare appName={appName} runs={runs} />
        </Suspense>
      ) : null}
      <div
        role="group"
        aria-label={tp('runsFilter.label')}
        className="flex gap-1"
      >
        {FILTERS.map((f) => (
          <Button
            key={f}
            type="button"
            size="sm"
            variant={filter === f ? 'secondary' : 'ghost'}
            aria-pressed={filter === f}
            onClick={() => setFilter(f)}
          >
            {tp(`runsFilter.${f}`)}
          </Button>
        ))}
      </div>
      {shown.length === 0 ? (
        <p className="text-sm text-muted-foreground">{tp('runsFilter.none')}</p>
      ) : (
        <ResponsiveTable
          rows={shown}
          columns={columns}
          getRowId={(r) => r.id}
          ariaLabel={t('tables.pipelineRuns')}
          renderActions={(r) =>
            r.status === 'failed' || r.status === 'cancelled' ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={rerun.isPending}
                onClick={() =>
                  rerun.mutate(r.id, {
                    onError: (e) =>
                      toast.add({ title: e.message, type: 'error' }),
                  })
                }
              >
                {tp('detail.rerun')}
              </Button>
            ) : null
          }
        />
      )}
      {runs.length >= limit ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={isFetching}
          onClick={() => setLimit((n) => n + PIPELINE_RUNS_PAGE)}
        >
          {tp('runsTable.loadMore')}
        </Button>
      ) : null}
    </div>
  )
}
