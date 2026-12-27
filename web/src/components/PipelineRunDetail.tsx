import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  RotateCwGlassIcon,
  SquareGlassIcon,
  ThumbsDownGlassIcon,
  ThumbsUpGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import {
  isTerminalStatus,
  useCancelPipelineRun,
  useDecidePipelineApproval,
  usePipelineRun,
  useRerunPipelineRun,
} from '../queries/pipelines'
import { useRerunFailedJobs } from '../queries/pipelineRunActions'
import { usePipelineRunEvents } from '../hooks/usePipelineRunEvents'
import { rerunFailedState } from '../lib/pipelineRunActions'
import { withLiveStatus } from '../lib/pipelineRunEvents'
import type { PipelineApproval, PipelineRun } from '../types/pipelines'
import { formatCostMicros, formatDuration } from '../lib/pipelineStatus'
import { PipelineRunGraph } from './PipelineRunGraph'
import { PipelineArtifactsPanel } from './PipelineArtifactsPanel'
import { PipelineFailureSummary } from './PipelineFailureSummary'
import { PipelineFixRequest } from './PipelineFixRequest'
import { PipelineFixes } from './PipelineFixes'
import { PipelineActionButton } from './PipelineActionButton'
import { PipelineHoldGate } from './PipelineHoldGate'
import { PipelineJobList } from './PipelineJobList'
import { PipelineTestReportPanel } from './PipelineTestReportPanel'
import { PipelineRunMeta } from './PipelineRunMeta'
import { PipelineUpstream } from './PipelineUpstream'
import { PipelineReportLink } from './PipelineReportLink'
import { PipelineRunLogs } from './PipelineRunLogs'
import { PipelineStatusBadge } from './PipelineStatusBadge'
import { PipelineStepList } from './PipelineStepList'
import { PipelineTrustNotice } from './PipelineTrustNotice'
import { Alert } from '@/components/ui/alert'

const PipelineStatusLinkCard = lazy(() =>
  import('./PipelineStatusLinkCard').then((m) => ({
    default: m.PipelineStatusLinkCard,
  })),
)

function ApprovalGate({
  app,
  runId,
  approval,
}: {
  app: string
  runId: string
  approval: PipelineApproval
}) {
  const { t } = useTranslation('pipelines')
  const [comment, setComment] = useState('')
  const decide = useDecidePipelineApproval(app, runId)
  const act = (decision: 'approved' | 'rejected') =>
    decide.mutate(
      { approvalId: approval.id, decision, comment },
      { onError: (e) => toast.add({ title: e.message, type: 'error' }) },
    )
  return (
    <Alert
      variant="warning"
      role="status"
      className="flex flex-wrap items-center gap-2 p-3"
    >
      <div className="min-w-48 flex-1">
        <p className="font-medium text-foreground">{approval.message}</p>
        <p className="text-xs text-muted-foreground">
          {t('detail.approvalWaits', {
            job: approval.job,
            ability: approval.required_ability,
          })}
        </p>
      </div>
      <Input
        value={comment}
        onChange={(e) => setComment(e.target.value)}
        placeholder={t('detail.approvalCommentPlaceholder')}
        aria-label={t('detail.approvalComment')}
        className="w-48"
      />
      <Button disabled={decide.isPending} onClick={() => act('approved')}>
        <ThumbsUpGlassIcon size="1.4em" aria-hidden="true" />
        {t('detail.approve')}
      </Button>
      <Button
        variant="destructive"
        disabled={decide.isPending}
        onClick={() => act('rejected')}
      >
        <ThumbsDownGlassIcon size="1.4em" aria-hidden="true" />
        {t('detail.reject')}
      </Button>
    </Alert>
  )
}

function RunHeader({ app, run }: { app: string; run: PipelineRun }) {
  const { t } = useTranslation('pipelines')
  const cancel = useCancelPipelineRun(app)
  const rerun = useRerunPipelineRun(app)
  const rerunFailed = useRerunFailedJobs(app, run.id)
  const navigate = useNavigate()
  const active = !isTerminalStatus(run.status)
  const [confirmingCancel, setConfirmingCancel] = useState(false)
  return (
    <div className="flex flex-wrap items-start justify-between gap-3">
      <div className="min-w-0">
        <h2 className="flex flex-wrap items-center gap-2 text-base font-semibold text-foreground">
          {run.pipeline_name} #{run.number}
          <PipelineStatusBadge status={run.status} />
        </h2>
        <p className="mt-1 text-xs text-muted-foreground">
          {run.upstream ? (
            <PipelineUpstream run={run} />
          ) : run.actor ? (
            t('detail.trigger', {
              trigger: t(`trigger.${run.trigger}`, {
                defaultValue: run.trigger,
              }),
              actor: run.actor,
            })
          ) : (
            t('detail.triggerNoActor', {
              trigger: t(`trigger.${run.trigger}`, {
                defaultValue: run.trigger,
              }),
            })
          )}
          {run.ref ? ` on ${run.ref}` : ''}
          {run.commit_sha ? ` at ${run.commit_sha.slice(0, 8)}` : ''}
          {run.started_at
            ? ` (${formatDuration(run.started_at, run.finished_at)})`
            : ''}
        </p>
        {run.cost_micros ? (
          <p className="mt-1 text-xs text-muted-foreground">
            {t('insights.runCost', {
              cost: formatCostMicros(run.cost_micros),
              minutes: ((run.compute_seconds ?? 0) / 60).toFixed(1),
            })}
          </p>
        ) : null}
        {run.reason ? (
          <p className="mt-1 text-sm text-muted-foreground">{run.reason}</p>
        ) : null}
        {run.report ? (
          <p className="mt-1 text-xs">
            <PipelineReportLink report={run.report} />
          </p>
        ) : null}
      </div>
      <div className="flex flex-wrap gap-2">
        {active ? (
          <Button
            variant="destructive"
            size="sm"
            disabled={cancel.isPending}
            onClick={() => setConfirmingCancel(true)}
          >
            <SquareGlassIcon size="1.4em" aria-hidden="true" />
            {t('detail.cancel')}
          </Button>
        ) : null}
        <ConfirmDialog
          open={confirmingCancel && active}
          onOpenChange={setConfirmingCancel}
          title={t('detail.cancelTitle', { number: run.number })}
          description={t('detail.cancelBody')}
          confirmLabel={t('detail.cancelConfirm')}
          cancelLabel={t('detail.cancelKeep')}
          tone="destructive"
          pending={cancel.isPending}
          onConfirm={() =>
            cancel.mutate(run.id, {
              onSuccess: () => setConfirmingCancel(false),
              onError: (e) => toast.add({ title: e.message, type: 'error' }),
            })
          }
        />
        <PipelineActionButton
          variant="outline"
          size="sm"
          state={rerunFailedState(run, run.jobs ?? [])}
          pending={rerunFailed.isPending}
          onClick={() =>
            rerunFailed.mutate(undefined, {
              onError: (e) => toast.add({ title: e.message, type: 'error' }),
            })
          }
        >
          <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
          {t('runView.rerunFailed')}
        </PipelineActionButton>
        <Button
          variant="outline"
          size="sm"
          disabled={rerun.isPending}
          onClick={() =>
            rerun.mutate(run.id, {
              onSuccess: (next) =>
                void navigate({
                  to: '/apps/$name/pipelines/runs/$runId',
                  params: { name: app, runId: next.id },
                }),
              onError: (e) => toast.add({ title: e.message, type: 'error' }),
            })
          }
        >
          <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
          {t('detail.rerun')}
        </Button>
      </div>
    </div>
  )
}

export function PipelineRunDetail({
  app,
  runId,
  job: picked = '',
  step,
  onPick,
}: {
  app: string
  runId: string
  job?: string
  step?: number
  onPick: (job: string, step?: number) => void
}) {
  const { t } = useTranslation('pipelines')
  const { data: polled, isLoading, error, refetch } = usePipelineRun(app, runId)
  const live = usePipelineRunEvents(
    app,
    runId,
    !!polled && !isTerminalStatus(polled.status),
  )
  const run = polled ? withLiveStatus(polled, live) : undefined
  // A linked or opened step brings its log into view once it has rendered.
  const logRef = useRef<HTMLDivElement>(null)
  const revealLog = useRef(step !== undefined)
  useEffect(() => {
    if (revealLog.current && logRef.current) {
      revealLog.current = false
      logRef.current.scrollIntoView?.({ block: 'nearest' })
    }
  })

  if (isLoading) {
    return <Skeleton className="h-64 w-full" />
  }
  if (error || !run) {
    return (
      <EmptyState
        icon={<CircleAlertGlassIcon className="size-6 text-tone-danger" />}
        title={error ? t('detail.loadFailed') : t('detail.notFound')}
        description={error?.message ?? t('detail.gone')}
        action={
          error ? (
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                void refetch()
              }}
            >
              {t('detail.retry')}
            </Button>
          ) : undefined
        }
      />
    )
  }
  const jobs = run.jobs ?? []
  const selectedKey =
    picked ||
    jobs.find((j) => j.status === 'failed')?.key ||
    jobs.find((j) => j.status === 'running')?.key ||
    jobs[0]?.key ||
    ''
  const selected = jobs.find((j) => j.key === selectedKey)
  const pending = (run.approvals ?? []).filter((a) => !a.decision)
  const usesArtifacts = jobs.some((j) =>
    j.steps.some((s) => s.kind === 'artifact-collect'),
  )

  return (
    <section className="space-y-4 rounded-lg border border-border p-4">
      <p className="text-xs">
        <Link
          to="/apps/$name/pipelines"
          params={{ name: app }}
          className="text-muted-foreground underline underline-offset-2"
        >
          {t('detail.allPipelines')}
        </Link>
      </p>
      <RunHeader app={app} run={run} />
      <PipelineTrustNotice run={run} />
      {run.hold && run.hold.state === 'pending' ? (
        <PipelineHoldGate app={app} runId={run.id} hold={run.hold} />
      ) : null}
      {pending.map((a) => (
        <ApprovalGate key={a.id} app={app} runId={run.id} approval={a} />
      ))}
      <PipelineFailureSummary
        run={run}
        onOpen={(key, failed) => {
          revealLog.current = true
          // Already picked means no re-render, so scroll now as well.
          logRef.current?.scrollIntoView?.({ block: 'nearest' })
          onPick(key, failed)
        }}
      />
      <PipelineFixes app={app} run={run} />
      <PipelineFixRequest app={app} run={run} />
      {jobs.length > 0 ? (
        <PipelineRunGraph
          jobs={jobs}
          selected={selectedKey}
          onSelect={(key) => onPick(key)}
        />
      ) : (
        <p className="text-sm text-muted-foreground">{t('detail.waiting')}</p>
      )}
      {jobs.length > 0 ? (
        <PipelineJobList
          app={app}
          run={run}
          live={live}
          selected={selectedKey}
          onSelect={(key) => onPick(key)}
        />
      ) : null}
      {selected ? (
        <div className="space-y-3">
          <h3 className="flex flex-wrap items-center gap-2 text-sm font-semibold text-foreground">
            {selected.key}
            <PipelineStatusBadge status={selected.status} />
            {selected.started_at ? (
              <span className="text-xs font-normal tabular-nums text-muted-foreground">
                {formatDuration(selected.started_at, selected.finished_at)}
              </span>
            ) : null}
          </h3>
          {selected.test_report ? (
            <PipelineTestReportPanel report={selected.test_report} />
          ) : null}
          <PipelineStepList
            job={selected}
            step={step}
            onPickStep={(next) => onPick(selected.key, next)}
          />
          <div ref={logRef}>
            <PipelineRunLogs
              app={app}
              runId={run.id}
              job={selected.key}
              step={step}
              live={!isTerminalStatus(run.status)}
            />
          </div>
        </div>
      ) : null}
      <Suspense fallback={<Skeleton className="h-16 w-full" />}>
        <PipelineStatusLinkCard key={run.id} app={app} runId={run.id} />
      </Suspense>
      <div className="grid gap-4 border-t border-border pt-4 lg:grid-cols-2">
        <PipelineRunMeta run={run} />
        {usesArtifacts ? (
          <PipelineArtifactsPanel
            app={app}
            runId={run.id}
            revision={(run.jobs ?? []).map((j) => j.status).join()}
          />
        ) : null}
      </div>
    </section>
  )
}
