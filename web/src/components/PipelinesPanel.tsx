import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { nextRunDisplay } from '../lib/nextRun'
import {
  BinaryTreeGlassIcon,
  PencilGlassIcon,
  PlusGlassIcon,
  TrashGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { EmptyState } from '@/components/ui/empty-state'
import { Switch } from '@/components/ui/switch'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import {
  useDeletePipeline,
  usePipeline,
  usePipelines,
  useSavePipeline,
} from '../queries/pipelines'
import type { Pipeline } from '../types/pipelines'
import { PipelineInsightsCard } from './PipelineInsightsCard'
import { PipelineTemplatesDialog } from './PipelineTemplatesDialog'
import { PipelineRunsTable } from './PipelineRunsTable'
import { PipelineStatusBadge } from './PipelineStatusBadge'
import { PipelineStepCacheCard } from './PipelineStepCacheCard'
import { PipelinePrSecretsBadge } from './PipelineTrustNotice'
import { PipelineSyncBar } from './PipelineSyncBar'
import { PipelineTriggerLog } from './PipelineTriggerLog'
import { PipelineWebhookDialog } from './PipelineWebhookDialog'
import { RunPipelineDialog } from './RunPipelineDialog'

function EnabledSwitch({
  appName,
  pipeline,
}: {
  appName: string
  pipeline: Pipeline
}) {
  const save = useSavePipeline(appName)
  const { data: full } = usePipeline(appName, pipeline.name)
  return (
    <Switch
      checked={pipeline.enabled}
      disabled={save.isPending || !full?.yaml}
      aria-label={`Enable ${pipeline.name}`}
      onCheckedChange={(enabled) =>
        save.mutate(
          {
            existing: pipeline.name,
            req: { yaml: full?.yaml ?? '', enabled },
          },
          { onError: (e) => toast.add({ title: e.message, type: 'error' }) },
        )
      }
    />
  )
}

function DeletePipelineDialog({
  appName,
  pipeline,
}: {
  appName: string
  pipeline: Pipeline
}) {
  const [open, setOpen] = useState(false)
  const del = useDeletePipeline(appName)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) del.reset()
  }

  return (
    <>
      <Button
        variant="destructive"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <TrashGlassIcon size="1.4em" aria-hidden="true" />
        Delete
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={
          <span className="flex items-center gap-1.5 text-destructive">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            Delete &ldquo;{pipeline.name}&rdquo;?
          </span>
        }
        subtitle="This deletes the pipeline and its run history. This cannot be undone."
        focusBody
      >
        <div className="grid gap-4">
          {del.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>{del.error.message}</AlertDescription>
            </Alert>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={del.isPending}
              onClick={() => {
                del.mutate(pipeline.name, {
                  onSuccess: () => {
                    setOpen(false)
                    toast.add({
                      title: `Pipeline "${pipeline.name}" deleted.`,
                      type: 'success',
                    })
                  },
                })
              }}
            >
              {del.isPending ? 'Deleting...' : 'Delete pipeline'}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}

function PipelineRow({
  appName,
  pipeline,
}: {
  appName: string
  pipeline: Pipeline
}) {
  const { t } = useTranslation('pipelines')
  const nextRun = nextRunDisplay(pipeline.next_run_at)
  return (
    <li className="flex flex-wrap items-center gap-3 rounded-lg border border-border p-3">
      <div className="min-w-48 flex-1">
        <p className="font-medium text-foreground">{pipeline.name}</p>
        <div className="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
          {(pipeline.triggers ?? []).map((t) => (
            <Badge key={t} variant="outline">
              {t}
            </Badge>
          ))}
          {pipeline.source === 'repo' ? (
            <Badge variant="muted" title={pipeline.source_sha}>
              repo {pipeline.source_sha?.slice(0, 7)}
            </Badge>
          ) : null}
          {pipeline.diverged ? (
            <Badge
              variant="warning"
              title="Edited after the last sync. The next sync keeps this version unless the repository is the source of truth."
            >
              edited since sync
            </Badge>
          ) : null}
          {pipeline.pr_secrets === 'none' ? <PipelinePrSecretsBadge /> : null}
          <span>{pipeline.jobs} jobs</span>
          {pipeline.last_run ? (
            <Link
              to="/apps/$name/pipelines/runs/$runId"
              params={{ name: appName, runId: pipeline.last_run.id }}
              className="inline-flex items-center gap-1"
            >
              #{pipeline.last_run.number}
              <PipelineStatusBadge status={pipeline.last_run.status} />
            </Link>
          ) : (
            <span>never run</span>
          )}
          {nextRun ? (
            <span>{t('nextScheduledRun', { time: nextRun })}</span>
          ) : null}
        </div>
      </div>
      <EnabledSwitch appName={appName} pipeline={pipeline} />
      <RunPipelineDialog appName={appName} pipeline={pipeline} />
      <PipelineWebhookDialog appName={appName} pipeline={pipeline} />
      <Link
        to="/apps/$name/pipelines/$pipeline"
        params={{ name: appName, pipeline: pipeline.name }}
        className={buttonVariants({ variant: 'outline', size: 'sm' })}
      >
        <PencilGlassIcon size="1.4em" aria-hidden="true" />
        Edit
      </Link>
      <DeletePipelineDialog appName={appName} pipeline={pipeline} />
    </li>
  )
}

export function PipelinesPanel({ appName }: { appName: string }) {
  const { data, isLoading, error, refetch } = usePipelines(appName)
  const pipelines = data ?? []
  const newLink = (
    <Link
      to="/apps/$name/pipelines/new"
      params={{ name: appName }}
      className={buttonVariants({ size: 'sm' })}
    >
      <PlusGlassIcon size="1.4em" aria-hidden="true" />
      New pipeline
    </Link>
  )
  return (
    <div className="space-y-4">
      <section className="rounded-lg border border-border p-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="flex items-center gap-1.5 text-sm font-semibold text-foreground">
              <BinaryTreeGlassIcon
                className="size-5 text-muted-foreground"
                aria-hidden="true"
              />
              Pipelines
            </h2>
            <p className="mt-1 text-xs text-muted-foreground">
              Test, build, and deploy with approvals, matrix jobs, and
              schedules, defined as YAML.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <PipelineTemplatesDialog appName={appName} />
            {newLink}
          </div>
        </div>
        <div className="mt-3 space-y-3">
          <PipelineSyncBar appName={appName} />
          {isLoading ? (
            <TableSkeleton columnCount={4} rowCount={2} />
          ) : error ? (
            <EmptyState
              icon={
                <TriangleAlertGlassIcon className="size-7 text-tone-warning" />
              }
              title="Pipelines could not be loaded"
              description={error.message}
              action={
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    void refetch()
                  }}
                >
                  Retry
                </Button>
              }
            />
          ) : pipelines.length === 0 ? (
            <EmptyState
              icon={<BinaryTreeGlassIcon className="size-6" />}
              title="No pipelines yet"
              description="Define triggers, jobs, and steps in YAML to run tests, build images, and deploy this app."
              action={newLink}
            />
          ) : (
            <ul className="space-y-2">
              {pipelines.map((p) => (
                <PipelineRow key={p.id} appName={appName} pipeline={p} />
              ))}
            </ul>
          )}
        </div>
      </section>
      <PipelineInsightsCard appName={appName} pipelines={pipelines} />
      <PipelineStepCacheCard appName={appName} />
      <section className="rounded-lg border border-border p-4">
        <h2 className="mb-3 text-sm font-semibold text-foreground">
          Run history
        </h2>
        <PipelineRunsTable appName={appName} />
      </section>
      <PipelineTriggerLog appName={appName} />
    </div>
  )
}
