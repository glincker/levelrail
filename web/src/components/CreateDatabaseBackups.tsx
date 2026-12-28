import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Switch } from '@/components/ui/switch'
import type { BackupTarget } from '../types/backupTarget'

/** The same daily 3am default the CLI wizard offers. */
export const DEFAULT_BACKUP_SCHEDULE = '0 3 * * *'

/** Daily backups on by default, or where to add a target when there is none. */
export function CreateDatabaseBackups({
  target,
  checked,
  onChange,
}: {
  target: BackupTarget | undefined
  checked: boolean
  onChange: (next: boolean) => void
}) {
  const { t } = useTranslation('common')
  const id = useId()

  if (!target) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('createDatabaseBackups.none')}{' '}
        <Link
          to="/settings/backup-targets"
          className="underline underline-offset-2"
        >
          {t('createDatabaseBackups.addTarget')}
        </Link>
      </p>
    )
  }

  return (
    <div className="flex items-start gap-2">
      <Switch id={id} checked={checked} onCheckedChange={onChange} />
      <label htmlFor={id} className="text-sm">
        <span className="font-medium">{t('createDatabaseBackups.label')}</span>
        <span className="block text-muted-foreground">
          {t('createDatabaseBackups.hint', { target: target.name })}
        </span>
      </label>
    </div>
  )
}

// ref: f84db28f4e53
