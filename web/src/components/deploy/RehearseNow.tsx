import { useTranslation } from 'react-i18next'
import { useMigrationRehearsals } from '../../queries/migrationRehearsal'
import { BackupRehearsal } from '../migrationRehearsal/MigrationRehearsalCard'

/** Restores each database's newest backup, the proof the require_rehearsal rule asks for. */
export function RehearseNow({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('migrationRehearsal')
  const { data, error } = useMigrationRehearsals(appName)
  if (error) {
    return (
      <p role="alert" className="text-sm text-tone-danger">
        {error.message}
      </p>
    )
  }
  return data?.databases.map((database) => (
    <BackupRehearsal
      key={database}
      appName={appName}
      database={database}
      label={t('backup.rehearseNow', { database })}
    />
  ))
}

// ref: fe676835ab6b
