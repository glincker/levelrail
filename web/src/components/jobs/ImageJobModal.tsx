import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RestoreGlassIcon, SquareGlassIcon } from '@thesvg/ui-react'
import { ImageJobStatusBadge } from './ImageJobStatusBadge'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { ModalShell } from '@/components/ui/modal-shell'
import { RoleGate } from '@/components/ui/RoleGate'
import { formatAbsoluteTime } from '@/lib/relativeTime'
import {
  isImageJobActive,
  useCancelImageJob,
  useImageJob,
  type ImageJob,
} from '@/queries/imageJobs'

function Output({ job }: { job: ImageJob }) {
  const { t } = useTranslation('schedules')
  const ref = useRef<HTMLPreElement>(null)
  const follow = useRef(true)
  // Follows new output until the reader scrolls up.
  useEffect(() => {
    const el = ref.current
    if (el && follow.current) el.scrollTop = el.scrollHeight
  }, [job.output])
  const active = isImageJobActive(job)
  return (
    <div className="space-y-1.5">
      <h3 className="text-sm font-medium">{t('imageJobs.output')}</h3>
      {job.output_start ? (
        <p className="text-xs text-muted-foreground">
          {t('imageJobs.outputCut')}
        </p>
      ) : null}
      <pre
        ref={ref}
        tabIndex={0}
        aria-label={t('imageJobs.output')}
        onScroll={(e) => {
          const el = e.currentTarget
          follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24
        }}
        className="max-h-96 min-h-24 overflow-auto rounded-md border border-glinr-code-border bg-glinr-code-bg p-3 font-mono text-xs break-all whitespace-pre-wrap text-glinr-code-fg"
      >
        {job.output_withheld
          ? t('imageJobs.outputWithheld')
          : job.output ||
            t(active ? 'imageJobs.outputWaiting' : 'imageJobs.outputEmpty')}
      </pre>
    </div>
  )
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm break-words">{value}</dd>
    </div>
  )
}

export function ImageJobModal({
  projectId,
  jobId,
  onClose,
  onRunAgain,
}: {
  projectId: string
  jobId: string
  onClose: () => void
  onRunAgain: (job: ImageJob) => void
}) {
  const { t } = useTranslation('schedules')
  const { data: job, isError, refetch } = useImageJob(projectId, jobId)
  const cancel = useCancelImageJob(projectId, jobId)
  const [confirming, setConfirming] = useState(false)
  const active = job !== undefined && isImageJobActive(job)

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={job?.image ?? t('imageJobs.jobTitle')}
      subtitle={job?.command || undefined}
      footerStatus={active ? t('imageJobs.closeKeepsRunning') : undefined}
      footer={
        <>
          {active ? (
            <RoleGate ability="write">
              <Button variant="outline" onClick={() => setConfirming(true)}>
                <SquareGlassIcon className="size-5" data-icon="inline-start" />
                {t('imageJobs.cancel')}
              </Button>
            </RoleGate>
          ) : null}
          {job && !active ? (
            <RoleGate ability="write">
              <Button variant="outline" onClick={() => onRunAgain(job)}>
                <RestoreGlassIcon className="size-5" data-icon="inline-start" />
                {t('imageJobs.runAgain')}
              </Button>
            </RoleGate>
          ) : null}
          <Button onClick={onClose}>{t('imageJobs.close')}</Button>
        </>
      }
    >
      {job ? (
        <div className="space-y-4">
          <div aria-live="polite" className="space-y-2">
            <ImageJobStatusBadge status={job.status} />
            {job.reason ? <p className="text-sm">{job.reason}</p> : null}
          </div>
          <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <Fact
              label={t('imageJobs.exitCode')}
              value={job.exit_code === undefined ? '-' : String(job.exit_code)}
            />
            <Fact
              label={t('imageJobs.started')}
              value={formatAbsoluteTime(job.started_at ?? job.created_at)}
            />
            <Fact
              label={t('imageJobs.limits')}
              value={t('imageJobs.limitsValue', {
                memory: job.memory_limit_mb,
                cpu: job.cpu_limit_millis / 1000,
                seconds: job.timeout_seconds,
              })}
            />
            <Fact
              label={t('imageJobs.variables')}
              value={job.env_names.join(', ') || '-'}
            />
          </dl>
          <Output job={job} />
        </div>
      ) : isError ? (
        <div className="flex flex-wrap items-center gap-3">
          <p className="text-sm">{t('imageJobs.jobError')}</p>
          <Button variant="outline" onClick={() => void refetch()}>
            {t('retry')}
          </Button>
        </div>
      ) : (
        <ListSkeleton />
      )}
      {job && isError ? (
        <Alert variant="warning" className="mt-3">
          <AlertDescription>{t('imageJobs.stale')}</AlertDescription>
        </Alert>
      ) : null}
      <ConfirmDialog
        open={confirming && active}
        onOpenChange={setConfirming}
        title={t('imageJobs.cancelTitle')}
        description={t('imageJobs.cancelBody')}
        confirmLabel={t('imageJobs.cancel')}
        cancelLabel={t('imageJobs.keepRunning')}
        tone="destructive"
        pending={cancel.isPending}
        error={cancel.error?.message}
        onConfirm={() =>
          cancel.mutate(undefined, { onSuccess: () => setConfirming(false) })
        }
      />
    </ModalShell>
  )
}

// ref: 5729d2d6045f
