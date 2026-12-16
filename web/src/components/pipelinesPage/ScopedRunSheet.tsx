import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { usePipelineRunEvents } from '../../hooks/usePipelineRunEvents'
import { withLiveStatus } from '../../lib/pipelineRunEvents'
import {
  ownerKey,
  parseOwnerKey,
  type PipelineOwner,
} from '../../lib/pipelineScope'
import { isTerminalStatus } from '../../queries/pipelines'
import { useScopedRun, useScopedRunAction } from '../../queries/scopedPipelines'
import { PipelineArtifactsPanel } from '../PipelineArtifactsPanel'
import { PipelineHoldGate } from '../PipelineHoldGate'
import { PipelineJobList } from '../PipelineJobList'
import { PipelineRunLogs } from '../PipelineRunLogs'
import { PipelineStatusBadge } from '../PipelineStatusBadge'
import { PipelineUpstream } from '../PipelineUpstream'

export default function ScopedRunSheet({
  owner,
  runId,
  onClose,
  onRunChange,
}: {
  owner: PipelineOwner
  runId: string
  onClose: () => void
  onRunChange: (runId: string) => void
}) {
  const { t } = useTranslation('pipelines')
  const { data: polled, error } = useScopedRun(owner, runId)
  // A new owner object each render would reopen the event stream.
  const key = ownerKey(owner)
  const target = useMemo(() => parseOwnerKey(key), [key])
  const live = usePipelineRunEvents(
    target,
    runId,
    !!polled && !isTerminalStatus(polled.status),
  )
  const run = polled ? withLiveStatus(polled, live) : undefined
  const action = useScopedRunAction(owner, runId)
  const [picked, setPicked] = useState('')
  const pending = (run?.approvals ?? []).filter((a) => !a.decision)
  const jobs = run?.jobs ?? []
  const selected =
    jobs.find((j) => j.key === picked) ??
    jobs.find((j) => j.status === 'failed') ??
    jobs.find((j) => j.status === 'running') ??
    jobs[0]
  const usesArtifacts = jobs.some((j) =>
    j.steps.some((s) => s.kind === 'artifact-collect'),
  )

  return (
    <Sheet open onOpenChange={(open) => (open ? undefined : onClose())}>
      <SheetContent side="right" className="sm:max-w-2xl">
        <SheetHeader>
          <SheetTitle>
            {run ? `${run.pipeline_name} #${run.number}` : t('page.run')}
          </SheetTitle>
        </SheetHeader>
        <SheetBody className="space-y-4 px-4 pb-4">
          {error ? (
            <Alert variant="destructive">
              <AlertDescription>{error.message}</AlertDescription>
            </Alert>
          ) : !run ? (
            <Skeleton className="h-32 w-full" />
          ) : (
            <>
              <div className="flex flex-wrap items-center gap-2">
                <PipelineStatusBadge status={run.status} />
                {isTerminalStatus(run.status) ? (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={action.isPending}
                    onClick={() =>
                      action.mutate(
                        { type: 'rerun' },
                        { onSuccess: (r) => r && onRunChange(r.id) },
                      )
                    }
                  >
                    {t('detail.rerun')}
                  </Button>
                ) : (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={action.isPending}
                    onClick={() => action.mutate({ type: 'cancel' })}
                  >
                    {t('detail.cancel')}
                  </Button>
                )}
                {run.reason && run.reason !== run.status ? (
                  <span className="text-xs text-muted-foreground">
                    {run.reason}
                  </span>
                ) : null}
              </div>
              {run.alert || run.upstream ? (
                <p className="text-sm text-muted-foreground">
                  <PipelineUpstream run={run} />
                </p>
              ) : null}
              {run.hold && run.hold.state === 'pending' ? (
                <PipelineHoldGate app={owner} runId={run.id} hold={run.hold} />
              ) : null}
              {pending.map((a) => (
                <div
                  key={a.id}
                  className="flex flex-wrap items-center gap-2 rounded-md border border-border p-2 text-sm"
                >
                  <span className="min-w-40 flex-1">{a.message || a.job}</span>
                  {(['approved', 'rejected'] as const).map((decision) => (
                    <Button
                      key={decision}
                      size="sm"
                      variant={decision === 'approved' ? 'default' : 'outline'}
                      disabled={action.isPending}
                      onClick={() =>
                        action.mutate({ type: 'approval', id: a.id, decision })
                      }
                    >
                      {t(
                        decision === 'approved'
                          ? 'detail.approve'
                          : 'detail.reject',
                      )}
                    </Button>
                  ))}
                </div>
              ))}
              {jobs.length > 0 ? (
                <PipelineJobList
                  app={owner}
                  run={run}
                  live={live}
                  selected={selected?.key ?? ''}
                  onSelect={setPicked}
                />
              ) : null}
              {selected ? (
                <PipelineRunLogs
                  app={owner}
                  runId={run.id}
                  job={selected.key}
                  live={!isTerminalStatus(run.status)}
                />
              ) : null}
              {usesArtifacts ? (
                <PipelineArtifactsPanel
                  app={owner}
                  runId={run.id}
                  revision={(run.jobs ?? []).map((j) => j.status).join()}
                />
              ) : null}
            </>
          )}
        </SheetBody>
      </SheetContent>
    </Sheet>
  )
}

// ref: f6d1afedfc03
