import { StatusBadge, type AttemptStatus } from './backupAttemptStatus'
import { BackupErrorHint } from './backups/BackupErrorHint'
import { cn } from '@/lib/utils'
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
      {status === 'failed' ? (
        <BackupErrorHint error={error} className="max-w-[20rem]" />
      ) : null}
      {(status === 'failed' || status === 'canceled') && error ? (
        <span
          className={cn(
            'max-w-[20rem] truncate text-xs',
            status === 'failed' ? 'text-destructive' : 'text-muted-foreground',
          )}
        >
          <ClipReveal text={error} />
          {error}
        </span>
      ) : null}
    </div>
  )
}
