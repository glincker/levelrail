import { StatusBadge, type AttemptStatus } from './backupAttemptStatus'
import { ClipReveal } from '@/components/ui/ClipReveal'

export function RestoreStatusCell({
  status,
  error,
}: {
  status: AttemptStatus
  error?: string
}) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <StatusBadge status={status} />
      {status === 'failed' && error ? (
        <span className="max-w-[20rem] truncate text-xs text-destructive">
          <ClipReveal text={error} />
          {error}
        </span>
      ) : null}
    </div>
  )
}
