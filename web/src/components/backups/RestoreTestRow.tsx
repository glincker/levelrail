import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { LoadError } from '../LoadError'
import { useBackupHistory } from '../../queries/backupHistory'
import { useBackupDrills } from '../../queries/backupProtection'
import { useStartDatabaseRestoreTest } from '../../queries/databaseRestoreTest'
import { CancelRunButton } from './CancelRunButton'
import { useDrillRefusedTargetIds } from './drillRefusal'
import { restoreTestSummary } from './restoreTestSummary'

const OffServerStep = lazy(() =>
  import('./OffServerStep').then((m) => ({ default: m.OffServerStep })),
)

// Restores the newest backup into a throwaway container; never the live database.
export function RestoreTestRow({ databaseName }: { databaseName: string }) {
  const { t } = useTranslation('backups')
  const drills = useBackupDrills({ database: databaseName, limit: 1 })
  const start = useStartDatabaseRestoreTest(databaseName)
  const history = useBackupHistory(databaseName)
  const refused = useDrillRefusedTargetIds()
  const latest = drills.data?.[0]
  const running = latest?.status === 'running' || start.isPending

  if (drills.isLoading || history.isLoading) {
    return <Skeleton className="h-9 w-full" />
  }
  if (history.isError) {
    return (
      <LoadError error={history.error} onRetry={() => void history.refetch()} />
    )
  }

  // The server tests the newest succeeded backup, so only its target decides.
  const stored = (history.data ?? []).filter((b) => b.status === 'succeeded')
  if (stored[0] && refused.has(stored[0].target_id)) {
    const count = stored.filter((b) => refused.has(b.target_id)).length
    return (
      <Suspense fallback={<Skeleton className="h-9 w-full" />}>
        <OffServerStep count={count} />
      </Suspense>
    )
  }

  function handleStart() {
    start.mutate(undefined, {
      onSuccess: () =>
        toast.add({
          title: t('restoreTest.startedTitle'),
          description: t('restoreTest.startedBody'),
          type: 'success',
        }),
      onError: (error) =>
        toast.add({
          title: t('restoreTest.startFailed'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <p
        className={
          latest?.status === 'failed'
            ? 'text-sm text-destructive'
            : 'text-sm text-muted-foreground'
        }
      >
        {restoreTestSummary(t, latest)}
      </p>
      <div className="flex items-center gap-2">
        {latest?.status === 'running' ? (
          <CancelRunButton kind="drill" id={latest.id} />
        ) : null}
        <Button
          variant="outline"
          size="sm"
          disabled={running}
          onClick={handleStart}
        >
          {t('restoreTest.button')}
        </Button>
      </div>
    </div>
  )
}
