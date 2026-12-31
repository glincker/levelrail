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
  const { t } = useTranslation('pipelines')
  const save = useSavePipeline(appName)
  const { data: full } = usePipeline(appName, pipeline.name)
  return (
    <Switch
      checked={pipeline.enabled}
      disabled={save.isPending || !full?.yaml}
      aria-label={t('panel.enable', { name: pipeline.name })}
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
  const { t } = useTranslation('pipelines')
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
        <TrashGlassIcon size="1.4em" aria-hidden="true" />{' '}
        {t('panel.delete')}{' '}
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
            {t('panel.deleteTitle', { name: pipeline.name })}
          </span>
        }
        subtitle={t('panel.deleteHint')}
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
              {' '}
              {t('panel.cancel')}{' '}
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
                      title: t('panel.deleted', { name: pipeline.name }),
                      type: 'success',
                    })
                  },
                })
              }}
            >
              {del.isPending ? t('panel.deleting') : t('panel.deletePipeline')}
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
          {(pipeline.triggers ?? []).map((trigger) => (
            <Badge key={trigger} variant="outline">
              {' '}
              {trigger}
            </Badge>
          ))}
          {pipeline.source === 'repo' ? (
            <Badge variant="muted" title={pipeline.source_sha}>
              {t('panel.repo', { sha: pipeline.source_sha?.slice(0, 7) })}
            </Badge>
          ) : null}
          {pipeline.diverged ? (
            <Badge variant="warning" title={t('panel.divergedTitle')}>
              {t('panel.diverged')}
            </Badge>
          ) : null}
          {pipeline.pr_secrets === 'none' ? <PipelinePrSecretsBadge /> : null}
          <span>{t('panel.jobs', { total: pipeline.jobs })}</span>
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
            <span>{t('panel.neverRun')}</span>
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
        <PencilGlassIcon size="1.4em" aria-hidden="true" />{' '}
        {t('panel.edit')}{' '}
      </Link>
      <DeletePipelineDialog appName={appName} pipeline={pipeline} />
    </li>
  )
}

export function PipelinesPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('pipelines')
  const { data, isLoading, error, refetch } = usePipelines(appName)
  const pipelines = data ?? []
  const newLink = (
    <Link
      to="/apps/$name/pipelines/new"
      params={{ name: appName }}
      className={buttonVariants({ size: 'sm' })}
    >
      <PlusGlassIcon size="1.4em" aria-hidden="true" />{' '}
      {t('panel.newPipeline')}{' '}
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
              />{' '}
              {t('panel.title')}{' '}
            </h2>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('panel.hint')}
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
              title={t('panel.loadFailed')}
              description={error.message}
              action={
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    void refetch()
                  }}
                >
                  {' '}
                  {t('panel.retry')}{' '}
                </Button>
              }
            />
          ) : pipelines.length === 0 ? (
            <EmptyState
              icon={<BinaryTreeGlassIcon className="size-6" />}
              title={t('panel.emptyTitle')}
              description={t('panel.emptyHint')}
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
          {t('panel.history')}{' '}
        </h2>
        <PipelineRunsTable appName={appName} />
      </section>
      <PipelineTriggerLog appName={appName} />
    </div>
  )
}
