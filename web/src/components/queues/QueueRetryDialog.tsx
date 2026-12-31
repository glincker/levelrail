import { LoadError } from '@/components/LoadError'
import { useEffect } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SkeletonLine } from '@/components/kit'
import { appQueueKeys } from '../../queries/appQueues'
import {
  parseRetryResult,
  runIsActive,
  useQueueRetry,
  useQueueRetryRun,
  type QueueRetryTarget,
} from '../../queries/queueRetry'

const RESULTS = [
  'done',
  'nothing_failed',
  'library_missing',
  'job_not_found',
  'job_not_failed',
  'connect_failed',
  'failed',
] as const

function RunStatus({ app, runId }: Readonly<{ app: string; runId: string }>) {
  const { t } = useTranslation('appQueues')
  const client = useQueryClient()
  const run = useQueueRetryRun(runId)
  const job = run.data
  const settled = job !== undefined && !runIsActive(job)
  useEffect(() => {
    if (settled)
      void client.invalidateQueries({ queryKey: appQueueKeys.all(app) })
  }, [settled, client, app])

  const result = settled ? parseRetryResult(job.output) : null
  const known = RESULTS.find((r) => r === result?.result)
  return (
    <div className="space-y-2 text-sm" aria-live="polite">
      {run.isError ? (
        <LoadError error={run.error} onRetry={() => void run.refetch()} />
      ) : null}
      <p>
        {!settled
          ? t('retry.running')
          : known
            ? t(`retry.result.${known}`)
            : t('retry.result.unknown')}
      </p>
      {result && result.retried !== null ? (
        <p className="text-muted-foreground">
          {t('retry.numbers', {
            retried: result.retried,
            errors: result.errors ?? t('unknown'),
            remaining: result.remaining ?? t('unknown'),
          })}
        </p>
      ) : null}
      <p className="font-mono text-xs wrap-anywhere text-muted-foreground">
        {t('retry.run', { id: runId })}
      </p>
      {settled && !known && job.output ? (
        <pre className="max-h-48 overflow-auto rounded-md border border-border p-2 text-xs">
          {job.output}
        </pre>
      ) : null}
    </div>
  )
}

// Previews the command first; nothing runs until the user confirms.
export function QueueRetryDialog({
  target,
  onClose,
}: Readonly<{ target: QueueRetryTarget; onClose: () => void }>) {
  const { t } = useTranslation('appQueues')
  const preview = useQueueRetry(target)
  const start = useQueueRetry(target)
  const { mutate: loadPreview } = preview
  useEffect(() => {
    loadPreview(true)
  }, [loadPreview])

  const plan = preview.data
  const runId = start.data?.run_id ?? ''
  const error = start.error ?? preview.error
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      keepOpenOnOutsidePress
      title={
        target.jobId
          ? t('retry.titleOne', { id: target.jobId })
          : t('retry.titleAll', { queue: target.queue })
      }
      subtitle={t('retry.subtitle')}
    >
      <div className="space-y-3">
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error.message}
          </p>
        ) : null}
        {runId ? (
          <RunStatus app={target.app} runId={runId} />
        ) : plan ? (
          <>
            {plan.all ? (
              <p className="text-sm">{t('retry.cap', { count: plan.cap })}</p>
            ) : null}
            <p className="text-sm">
              {t('retry.env', { names: plan.connection_env.join(', ') })}
            </p>
            <pre
              tabIndex={0}
              aria-label={t('retry.command')}
              className="max-h-64 overflow-auto rounded-md border border-border p-2 text-xs whitespace-pre-wrap"
            >
              {plan.command.join(' ')}
            </pre>
          </>
        ) : error ? null : (
          <SkeletonLine />
        )}
      </div>
      <ModalFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {runId ? t('retry.close') : t('retry.cancel')}
        </Button>
        {runId ? null : (
          <Button
            type="button"
            writeAction
            disabled={!plan || start.isPending}
            onClick={() => {
              start.mutate(false)
            }}
          >
            {t('retry.confirm')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: f5a50d025327
