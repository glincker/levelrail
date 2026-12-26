import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  RotateCwGlassIcon,
  ServerGlassIcon,
  SquareGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import type { RunTarget } from '../lib/pipelineScope'
import { cancelJobState, retryJobState } from '../lib/pipelineRunActions'
import { jobEnvironment } from '../lib/pipelineEnvironment'
import { jobMeta, type LiveRunState } from '../lib/pipelineRunEvents'
import {
  useCancelPipelineJob,
  useRetryPipelineJob,
} from '../queries/pipelineRunActions'
import type { PipelineRun } from '../types/pipelines'
import { PipelineActionButton } from './PipelineActionButton'
import { PipelineCacheChip } from './PipelineCacheChip'
import { PipelineStatusBadge } from './PipelineStatusBadge'
import { ClipReveal } from '@/components/ui/ClipReveal'

// One row per job: stage, node and why, cache, and its own retry and cancel.
export function PipelineJobList({
  app,
  run,
  live,
  selected,
  onSelect,
}: {
  app: RunTarget
  run: PipelineRun
  live: LiveRunState
  selected: string
  onSelect: (key: string) => void
}) {
  const { t } = useTranslation('pipelines')
  const retry = useRetryPipelineJob(app, run.id)
  const cancel = useCancelPipelineJob(app, run.id)
  const [confirming, setConfirming] = useState<string | null>(null)
  const jobs = run.jobs ?? []
  const onError = (e: Error) => toast.add({ title: e.message, type: 'error' })

  return (
    <>
      <ul
        aria-label={t('runView.jobsLabel')}
        className="divide-y divide-border rounded-lg border border-border text-sm"
      >
        {jobs.map((j) => {
          const meta = jobMeta(run.view?.stages, live, j.key)
          const env = jobEnvironment(j)
          return (
            <li
              key={j.key}
              className={cn(
                'flex flex-wrap items-center gap-x-2 gap-y-1 px-3 py-1.5',
                j.key === selected && 'bg-primary/10',
              )}
            >
              <button
                type="button"
                aria-pressed={j.key === selected}
                onClick={() => onSelect(j.key)}
                className="rounded font-medium text-foreground hover:underline focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
              >
                {j.key}
              </button>
              <PipelineStatusBadge status={j.status} />
              {env ? (
                <Badge variant={env.held ? 'warning' : 'accent'}>
                  {t('runView.environment', { name: env.name })}
                  {env.held ? (
                    <span className="font-normal">
                      {t('runView.heldForApproval')}
                    </span>
                  ) : null}
                </Badge>
              ) : null}
              {meta.stage ? (
                <Badge variant="outline">
                  {t('runView.stage', { stage: meta.stage })}
                </Badge>
              ) : null}
              {meta.node ? (
                <Tooltip>
                  <TooltipTrigger
                    render={
                      <Badge
                        variant="muted"
                        tabIndex={0}
                        className="focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
                      >
                        <ServerGlassIcon aria-hidden="true" />
                        {meta.node}
                        {meta.nodeWhy ? (
                          <span className="max-w-48 truncate font-normal">
                            <ClipReveal text={meta.nodeWhy} />
                            {meta.nodeWhy}
                          </span>
                        ) : null}
                      </Badge>
                    }
                  />
                  <TooltipContent>
                    {meta.nodeWhy
                      ? t('runView.nodeWhy', {
                          node: meta.node,
                          why: meta.nodeWhy,
                        })
                      : t('runView.node', { node: meta.node })}
                  </TooltipContent>
                </Tooltip>
              ) : null}
              {meta.cache ? <PipelineCacheChip cache={meta.cache} /> : null}
              <span className="ml-auto flex gap-1.5">
                <PipelineActionButton
                  variant="outline"
                  size="sm"
                  state={retryJobState(run, j)}
                  pending={retry.isPending}
                  onClick={() => retry.mutate(j.key, { onError })}
                >
                  <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
                  {t('runView.retryJob')}
                  <span className="sr-only">{j.key}</span>
                </PipelineActionButton>
                <PipelineActionButton
                  variant="outline"
                  size="sm"
                  state={cancelJobState(run, j)}
                  onClick={() => setConfirming(j.key)}
                >
                  <SquareGlassIcon size="1.4em" aria-hidden="true" />
                  {t('runView.cancelJob')}
                  <span className="sr-only">{j.key}</span>
                </PipelineActionButton>
              </span>
            </li>
          )
        })}
      </ul>
      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(open) => {
          if (!open) setConfirming(null)
        }}
        tone="destructive"
        title={t('runView.cancelConfirmTitle', { job: confirming ?? '' })}
        description={t('runView.cancelConfirmBody')}
        confirmLabel={t('runView.cancelJob')}
        pending={cancel.isPending}
        onConfirm={() => {
          if (!confirming) return
          cancel.mutate(confirming, {
            onError,
            onSettled: () => setConfirming(null),
          })
        }}
      />
    </>
  )
}
