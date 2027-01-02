import { Suspense, lazy } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { TargetSetupForm } from '@/components/backups/TargetSetupForm'
import type { BackupTarget } from '@/types/backupTarget'

// The other destination types (local directory, SFTP, NAS) live in the shared dialog.
const CreateBackupTargetDialog = lazy(() =>
  import('@/components/CreateBackupTargetDialog').then((m) => ({
    default: m.CreateBackupTargetDialog,
  })),
)

/** BackupTargetSetup is the shared destination form inside the database backup wizard. */
export function BackupTargetSetup({
  onCreated,
  onCancel,
}: Readonly<{
  onCreated: (target: BackupTarget) => void
  onCancel?: () => void
}>) {
  const { t } = useTranslation('dbBackupSetup')
  const { t: tb } = useTranslation('backups')
  return (
    <div className="space-y-3">
      <TargetSetupForm onCreated={onCreated} />
      <Suspense fallback={null}>
        <CreateBackupTargetDialog
          triggerLabel={tb('destinationTest.otherTypes')}
          onCreated={onCreated}
        />
      </Suspense>
      {onCancel ? (
        <Button type="button" variant="ghost" onClick={onCancel}>
          {t('cancel')}
        </Button>
      ) : null}
    </div>
  )
}
