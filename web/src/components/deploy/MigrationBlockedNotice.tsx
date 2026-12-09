import { useTranslation } from 'react-i18next'
import { parseMigrationRefusal } from '@/lib/migrationFindings'
import { MigrationFindingList } from '../MigrationFindingList'

export function MigrationBlockedNotice({ error }: { error: Error | null }) {
  const { t } = useTranslation('migrationSafety')
  const refusal = error ? parseMigrationRefusal(error.message) : null
  if (!refusal) return null
  return (
    <div
      role="alert"
      className="space-y-2 rounded-lg border border-destructive p-3"
    >
      <p className="text-sm font-medium text-destructive">
        {t('blockedTitle')}
      </p>
      <p className="text-xs text-muted-foreground">{refusal.summary}</p>
      <MigrationFindingList findings={refusal.findings} />
    </div>
  )
}

// ref: de7de9042184
