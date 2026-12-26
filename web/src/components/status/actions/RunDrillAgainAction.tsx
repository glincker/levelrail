import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { runRowAction } from '@/lib/rowRuns'
import { backupHistoryListQueryOptions } from '@/queries/backupHistory'
import type { FixActionProps } from './shared'

export function RunDrillAgainAction({ feed }: FixActionProps) {
  const { can } = useAbilities()
  if (!can('write:sensitive')) return null
  return <DrillAgain database={feed.subject} />
}

function DrillAgain({ database }: { database: string }) {
  const { t } = useTranslation('fixBackups')
  const { t: tRun } = useTranslation('dashboard')
  const queryClient = useQueryClient()
  const [busy, setBusy] = useState(false)
  const history = useQuery({
    ...backupHistoryListQueryOptions(database),
    retry: false,
  })
  if (!history.data?.some((r) => r.status === 'succeeded')) return null
  return (
    <Button
      size="sm"
      disabled={busy}
      aria-label={t('drill.label', { name: database })}
      onClick={() => {
        setBusy(true)
        void runRowAction('drill-now', database, queryClient, tRun).finally(
          () => {
            setBusy(false)
          },
        )
      }}
    >
      {t('drill.button')}
    </Button>
  )
}

// ref: 390e6468516e
