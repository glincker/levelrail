import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useRenameCloudTarget } from '../../queries/cloudDrive'
import type { BackupTarget, CloudProvider } from '../../types/backupTarget'
import { ConnectCloudDriveDialog } from './ConnectCloudDriveDialog'

const CLOUD: readonly string[] = ['gdrive', 'dropbox', 'onedrive']

function RenameDialog({
  target,
  onClose,
}: Readonly<{ target: BackupTarget; onClose: () => void }>) {
  const { t } = useTranslation('cloudDrive')
  const rename = useRenameCloudTarget()
  const [name, setName] = useState(target.name)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('rename')}
    >
      <Input
        aria-label={t('name')}
        value={name}
        onChange={(e) => {
          setName(e.target.value)
        }}
      />
      {rename.error && (
        <p role="alert" className="text-sm text-destructive">
          {rename.error.message}
        </p>
      )}
      <ModalFooter>
        <Button
          type="button"
          disabled={name.trim() === '' || rename.isPending}
          onClick={() => {
            rename.mutate(
              { id: target.id, name: name.trim() },
              { onSuccess: onClose },
            )
          }}
        >
          {t('renameSave')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// Rename and reconnect exist only for cloud drive targets.
export function CloudTargetActions({
  target,
}: Readonly<{ target: BackupTarget }>) {
  const { t } = useTranslation('cloudDrive')
  const [renaming, setRenaming] = useState(false)
  if (!CLOUD.includes(target.provider)) return null
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          setRenaming(true)
        }}
      >
        {t('rename')}
      </Button>
      <ConnectCloudDriveDialog
        target={{
          id: target.id,
          name: target.name,
          provider: target.provider as CloudProvider,
        }}
      />
      {renaming && (
        <RenameDialog
          target={target}
          onClose={() => {
            setRenaming(false)
          }}
        />
      )}
    </>
  )
}

// ref: 62687553ed9d
