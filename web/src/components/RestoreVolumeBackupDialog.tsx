import { Suspense, lazy, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import {
  ExcludedPathsError,
  useTriggerVolumeRestore,
} from '../queries/volumeRestoreHistory'
import { useVolumeRestorePreview } from '../queries/volumeRestorePreview'
import { ConfirmRestoreDialog } from './RestoreBackupDialog'
import type { BackupHistoryRecord } from '../types/backupHistory'

const VolumeRestorePreviewPanel = lazy(() =>
  import('./VolumeRestorePreviewPanel').then((m) => ({
    default: m.VolumeRestorePreviewPanel,
  })),
)

// One succeeded app service volume backup's restore action, mirroring
// RestoreBackupDialog's exact shape for the database resource kind via
// the shared ConfirmRestoreDialog. A volume has no single global name the
// way a database does, so the string to type is "<app>/<volume>", the
// same composite identifier the CLI's own --confirm flag requires
// (cmd/levelrail-cli/app_volume_backups_restore.go).
export function RestoreVolumeBackupDialog({
  appName,
  volumeName,
  backup,
}: {
  appName: string
  volumeName: string
  backup: BackupHistoryRecord
}) {
  const { t } = useTranslation('backups')
  const target = `${appName}/${volumeName}`
  const [accepted, setAccepted] = useState<string[] | null>(null)
  const triggerRestore = useTriggerVolumeRestore(
    appName,
    volumeName,
    accepted !== null,
  )
  const refused =
    triggerRestore.error instanceof ExcludedPathsError
      ? triggerRestore.error.paths
      : null
  return (
    <ConfirmRestoreDialog
      target={target}
      confirmInputId="volume-restore-confirm-name"
      kind="volume"
      backupId={backup.id}
      triggerRestore={triggerRestore}
      note={t('volumeRestoreNote')}
      onClose={() => {
        setAccepted(null)
      }}
      preview={
        <>
          <Suspense fallback={null}>
            <VolumeRestorePreviewPanel
              appName={appName}
              volumeName={volumeName}
              backupId={backup.id}
            />
          </Suspense>
          <AcceptExcluded
            appName={appName}
            volumeName={volumeName}
            backupId={backup.id}
            refused={refused}
            accepted={accepted}
            onChange={setAccepted}
          />
        </>
      }
    />
  )
}

// The server refuses without this tick, so the paths come from its refusal when the
// comparison could not be made.
function AcceptExcluded({
  appName,
  volumeName,
  backupId,
  refused,
  accepted,
  onChange,
}: {
  appName: string
  volumeName: string
  backupId: string
  refused: string[] | null
  accepted: string[] | null
  onChange: (accepted: string[] | null) => void
}) {
  const { t } = useTranslation('backups')
  const id = useId()
  const preview = useVolumeRestorePreview(appName, volumeName, backupId)
  const paths = preview.data?.excluded_paths ?? refused ?? accepted ?? []
  if (paths.length === 0) return null
  return (
    <label htmlFor={id} className="flex items-start gap-2 text-sm">
      <Checkbox
        id={id}
        className="mt-0.5"
        checked={accepted !== null}
        onCheckedChange={(checked) => {
          onChange(checked ? paths : null)
        }}
      />
      <span className="min-w-0 break-words">
        {t('restoreCompare.acceptExcluded', { paths: paths.join(', ') })}
      </span>
    </label>
  )
}
