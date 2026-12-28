import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { backupErrorHint } from '@/lib/backupErrorHint'
import { cn } from '@/lib/utils'

export function BackupErrorHint({
  error,
  className,
}: Readonly<{ error?: string; className?: string }>) {
  const { t } = useTranslation('backups')
  const hint = error ? backupErrorHint(error) : null
  if (!hint) return null
  return (
    <span className={cn('text-xs text-destructive', className)}>
      {t(`errorHint.${hint}`)}{' '}
      <Link to="/settings/backup-targets" className="underline">
        {t('errorHint.link')}
      </Link>
    </span>
  )
}

// ref: 53dc9e1e8853
