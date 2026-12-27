import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { runRowAction } from '@/lib/rowRuns'
import { databaseDetailQueryOptions } from '@/queries/databases'
import type { FixActionProps } from './shared'

export function RunOverdueBackupAction({ feed }: FixActionProps) {
  // A late volume backup links to its app and has no database to back up.
  if (feed.link.startsWith('/apps/')) return null
  return <BackupNowButton database={feed.subject} />
}

/** Runs one backup to the database's saved target; hidden when it has none. */
export function BackupNowButton({ database }: { database: string }) {
  const { can } = useAbilities()
  if (!can('write:sensitive')) return null
  return <BackupNow database={database} />
}

function BackupNow({ database }: { database: string }) {
  const { t } = useTranslation('fixBackups')
  const { t: tRun } = useTranslation('dashboard')
  const queryClient = useQueryClient()
  const [busy, setBusy] = useState(false)
  const detail = useQuery({
    ...databaseDetailQueryOptions(database),
    retry: false,
  })
  if (!detail.data?.backup_target_id) return null
  return (
    <Button
      size="sm"
      disabled={busy}
      aria-label={t('backup.label', { name: database })}
      onClick={() => {
        setBusy(true)
        void runRowAction('backup-now', database, queryClient, tRun).finally(
          () => {
            setBusy(false)
          },
        )
      }}
    >
      {t('backup.button')}
    </Button>
  )
}

// ref: 38af19de6e3a
