import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ApiError } from '../../lib/apiError'
import type { StackPlanJob } from '../../queries/stackApply'

const APPROVAL_PENDING = 'approval_pending'

/** Links to the revision that must be decided before a new cloud plan can run. */
export function ApprovalPendingLink({
  stack,
  error,
}: Readonly<{ stack: string; error: unknown }>) {
  const { t: ta } = useTranslation('stackApply')
  if (!(error instanceof ApiError) || error.code !== APPROVAL_PENDING)
    return null
  return (
    <RevisionLink
      stack={stack}
      message={error.message}
      label={ta('reviewApproval')}
    />
  )
}

function RevisionLink({
  stack,
  message,
  label,
}: Readonly<{ stack: string; message: string; label: string }>) {
  const rev = Number(/revision (\d+)/.exec(message)?.[1]) || undefined
  return (
    <Link
      to="/settings/stacks"
      search={{ stack, rev }}
      className="text-sm underline"
    >
      {label}
    </Link>
  )
}

/** The state of a queued cloud plan that has no result yet. */
export function PlanJobStatus({
  stack,
  job,
  error,
  onRetry,
}: Readonly<{
  stack: string
  job: StackPlanJob | undefined
  error: Error | null
  onRetry: () => void
}>) {
  const { t: ta } = useTranslation('stackApply')
  const status = job?.status
  if (!error && (status === undefined || status === 'queued'))
    return <p role="status">{ta('planQueued')}</p>
  if (!error && status === 'running')
    return <p role="status">{ta('planRunning')}</p>
  let message = error?.message
  if (!message) {
    message =
      status === 'expired'
        ? ta('planExpired')
        : ta('planFailed', { code: job?.code ?? '-', error: job?.error ?? '' })
  }
  return (
    <div className="space-y-2">
      <p role="alert" className="text-destructive">
        {message}
      </p>
      {job?.code === APPROVAL_PENDING ? (
        <RevisionLink
          stack={stack}
          message={job.error ?? ''}
          label={ta('reviewApproval')}
        />
      ) : null}
      <Button type="button" size="sm" variant="outline" onClick={onRetry}>
        {ta('planRetry')}
      </Button>
    </div>
  )
}

// ref: 8c7d3c8b09c3
