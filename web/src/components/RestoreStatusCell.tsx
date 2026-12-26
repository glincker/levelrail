import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { StatusBadge, type AttemptStatus } from './backupAttemptStatus'
import { backupErrorHint } from '@/lib/backupErrorHint'
import { cn } from '@/lib/utils'
import { ClipReveal } from '@/components/ui/ClipReveal'

export function RestoreStatusCell({
  status,
  error,
}: {
  status: AttemptStatus
  error?: string
}) {
  const { t } = useTranslation('backups')
  const hint = status === 'failed' && error ? backupErrorHint(error) : null
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <StatusBadge status={status} />
      {hint ? (
        <span className="max-w-[20rem] text-xs text-destructive">
          {t(`errorHint.${hint}`)}{' '}
          <Link to="/settings/backup-targets" className="underline">
            {t('errorHint.link')}
          </Link>
        </span>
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
