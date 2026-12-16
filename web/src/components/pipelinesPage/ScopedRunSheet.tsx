import { useState } from 'react'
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
import type { PipelineOwner } from '../../lib/pipelineScope'
import { isTerminalStatus } from '../../queries/pipelines'
import {
  useScopedRun,
  useScopedRunAction,
  useScopedRunLogs,
} from '../../queries/scopedPipelines'
import type { PipelineJob } from '../../types/pipelines'
import { PipelineStatusBadge } from '../PipelineStatusBadge'
import { PipelineUpstream } from '../PipelineUpstream'

function JobLogs({
  owner,
  runId,
  job,
}: {
  owner: PipelineOwner
  runId: string
  job: PipelineJob
}) {
  const { t } = useTranslation('pipelines')
  const { data, error } = useScopedRunLogs(
    owner,
    runId,
    job.key,
    !isTerminalStatus(job.status),
  )
  return (
    <pre
      tabIndex={0}
      aria-label={t('page.logsFor', { job: job.name })}
      className="max-h-64 overflow-auto rounded-md bg-muted p-2 font-mono text-xs break-all whitespace-pre-wrap text-foreground"
    >
      {error
        ? error.message
        : data?.length
          ? data.map((l) => l.line).join('\n')
          : t('page.noLogs')}
    </pre>
  )
}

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
  const { data: run, error } = useScopedRun(owner, runId)
  const action = useScopedRunAction(owner, runId)
  const [openJob, setOpenJob] = useState('')
  const pending = (run?.approvals ?? []).filter((a) => !a.decision)

  return (
    <Sheet open onOpenChange={(open) => (open ? undefined : onClose())}>
      <SheetContent side="right" className="sm:max-w-xl">
        <SheetHeader>
          <SheetTitle>
            {run ? `${run.pipeline_name} #${run.number}` : t('page.run')}
          </SheetTitle>
        </SheetHeader>
        <SheetBody className="space-y-4">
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
                {run.reason ? (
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
              <ul className="space-y-2">
                {(run.jobs ?? []).map((job) => (
                  <li
                    key={job.key}
                    className="space-y-2 rounded-md border border-border p-2"
                  >
                    <div className="flex flex-wrap items-center gap-2 text-sm">
                      <PipelineStatusBadge status={job.status} />
                      <span className="font-medium">{job.name}</span>
                      <Button
                        size="sm"
                        variant="ghost"
                        className="ml-auto"
                        aria-expanded={openJob === job.key}
                        onClick={() =>
                          setOpenJob(openJob === job.key ? '' : job.key)
                        }
                      >
                        {t('page.logs')}
                      </Button>
                    </div>
                    {openJob === job.key ? (
                      <JobLogs owner={owner} runId={runId} job={job} />
                    ) : null}
                  </li>
                ))}
              </ul>
            </>
          )}
        </SheetBody>
      </SheetContent>
    </Sheet>
  )
}

// ref: f6d1afedfc03
