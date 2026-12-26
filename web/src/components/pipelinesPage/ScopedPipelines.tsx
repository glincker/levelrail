import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BinaryTreeGlassIcon,
  PlayGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { formatDateTime } from '@/lib/formatDate'
import { ownerKey, type PipelineOwner } from '../../lib/pipelineScope'
import {
  useDeleteScopedPipeline,
  useScopedPipelines,
  useScopedRuns,
  useStartScopedRun,
  type OwnedPipeline,
} from '../../queries/scopedPipelines'
import { PipelineStatusBadge } from '../PipelineStatusBadge'
import type { ProjectOption } from './CreatePipelineDialog'
import { PipelineUpstream } from '../PipelineUpstream'
import { ScopedRunDialog } from './ScopedRunDialog'

const ScopedDesignSheet = lazy(() => import('./ScopedDesignSheet'))

export function LoadFailed({
  message,
  onRetry,
}: {
  message: string
  onRetry: () => void
}) {
  const { t } = useTranslation('common')
  return (
    <Alert variant="destructive">
      <AlertDescription className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 flex-1">{message}</span>
        <Button type="button" size="sm" variant="outline" onClick={onRetry}>
          {t('actions.retry')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}

export function ScopedPipelines({
  owners,
  projects,
  showRuns,
  onOpenRun,
}: {
  owners: PipelineOwner[]
  projects: ProjectOption[]
  showRuns: boolean
  onOpenRun: (owner: PipelineOwner, runId: string) => void
}) {
  const { t } = useTranslation('pipelines')
  const { items, isLoading, error, retry } = useScopedPipelines(owners)
  const runs = useScopedRuns(showRuns ? owners : [])
  const start = useStartScopedRun()
  const remove = useDeleteScopedPipeline()
  const [doomed, setDoomed] = useState<OwnedPipeline | null>(null)
  const [prompting, setPrompting] = useState<OwnedPipeline | null>(null)
  const [viewing, setViewing] = useState<OwnedPipeline | null>(null)

  const ownerLabel = (o: PipelineOwner) =>
    o.kind === 'instance'
      ? t('page.scope.instance')
      : (projects.find((p) => p.id === o.id)?.name ?? o.id)

  if (isLoading) return <TableSkeleton columnCount={4} rowCount={2} />
  if (error) return <LoadFailed message={error.message} onRetry={retry} />
  const recent = [...runs].sort((a, b) =>
    b.run.created_at.localeCompare(a.run.created_at),
  )
  return (
    <section aria-label={t('page.shared')} className="space-y-2">
      <h2 className="text-sm font-semibold text-foreground">
        {t('page.shared')}
      </h2>
      {items.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('page.noShared')}</p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border bg-card">
          {items.map(({ owner, pipeline }) => (
            <li
              key={`${ownerKey(owner)}/${pipeline.name}`}
              className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm"
            >
              <span className="font-medium text-foreground">
                {pipeline.name}
              </span>
              <Badge variant="outline">{ownerLabel(owner)}</Badge>
              {pipeline.last_run ? (
                <button
                  type="button"
                  className="flex items-center gap-1.5 rounded-md text-xs text-muted-foreground underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                  onClick={() => {
                    if (pipeline.last_run) {
                      onOpenRun(owner, pipeline.last_run.id)
                    }
                  }}
                >
                  <PipelineStatusBadge status={pipeline.last_run.status} />#
                  {pipeline.last_run.number}
                </button>
              ) : null}
              <span className="ml-auto flex gap-1">
                <Button
                  size="sm"
                  variant="outline"
                  aria-label={t('page.designNamed', { name: pipeline.name })}
                  onClick={() => setViewing({ owner, pipeline })}
                >
                  <BinaryTreeGlassIcon size="1.4em" aria-hidden="true" />
                  {t('page.design')}
                </Button>
                <Button
                  size="sm"
                  disabled={!pipeline.enabled || start.isPending}
                  aria-label={t('page.runNamed', { name: pipeline.name })}
                  onClick={() => {
                    if (pipeline.parameters?.length) {
                      setPrompting({ owner, pipeline })
                      return
                    }
                    start.mutate(
                      { owner, name: pipeline.name, req: {} },
                      { onSuccess: (r) => onOpenRun(owner, r.id) },
                    )
                  }}
                >
                  <PlayGlassIcon size="1.4em" aria-hidden="true" />
                  {t('run.button')}
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  aria-label={t('page.deleteNamed', { name: pipeline.name })}
                  onClick={() => setDoomed({ owner, pipeline })}
                >
                  <TrashGlassIcon size="1.4em" aria-hidden="true" />
                </Button>
              </span>
            </li>
          ))}
        </ul>
      )}
      {recent.length > 0 ? (
        <>
          <h3 className="pt-2 text-sm font-semibold text-foreground">
            {t('page.recentRuns')}
          </h3>
          <ul className="max-h-72 divide-y divide-border overflow-auto rounded-lg border border-border bg-card">
            {recent.map(({ owner, run }) => (
              <li key={run.id}>
                <button
                  type="button"
                  onClick={() => onOpenRun(owner, run.id)}
                  className="flex w-full flex-wrap items-center gap-2 px-3 py-2 text-left text-sm hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset"
                >
                  <PipelineStatusBadge status={run.status} />
                  <span className="font-medium">
                    {run.pipeline_name} #{run.number}
                  </span>
                  {run.alert || run.upstream ? (
                    <span className="text-xs text-muted-foreground">
                      <PipelineUpstream run={run} linked={false} />
                    </span>
                  ) : null}
                  <span className="ml-auto text-xs text-muted-foreground">
                    {formatDateTime(new Date(run.created_at))}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </>
      ) : null}
      <Suspense fallback={null}>
        {viewing ? (
          <ScopedDesignSheet
            owner={viewing.owner}
            name={viewing.pipeline.name}
            onClose={() => setViewing(null)}
          />
        ) : null}
      </Suspense>
      {prompting ? (
        <ScopedRunDialog
          owned={prompting}
          onClose={() => setPrompting(null)}
          onStarted={(id) => {
            setPrompting(null)
            onOpenRun(prompting.owner, id)
          }}
        />
      ) : null}
      <ConfirmDialog
        open={doomed !== null}
        onOpenChange={(open) => {
          if (!open) {
            setDoomed(null)
            remove.reset()
          }
        }}
        title={t('page.deleteNamed', { name: doomed?.pipeline.name ?? '' })}
        description={t('page.deleteBody')}
        confirmLabel={t('page.delete')}
        tone="destructive"
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          if (!doomed) return
          remove.mutate(
            { owner: doomed.owner, name: doomed.pipeline.name },
            { onSuccess: () => setDoomed(null) },
          )
        }}
      />
    </section>
  )
}

// ref: f27e78a2923f
