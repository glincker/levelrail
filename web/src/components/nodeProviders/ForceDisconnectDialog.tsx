import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { isBorrowedKeyConflict } from '@/lib/apiError'
import type { useDisconnectNodeProvider } from '../../queries/nodeProvision'

// Opens when the server refuses a disconnect because the key is still borrowed.
export function ForceDisconnectDialog({
  disconnect,
  provider,
  label,
  onClose,
  onDone,
}: Readonly<{
  disconnect: ReturnType<typeof useDisconnectNodeProvider>
  provider: string
  label: string
  onClose: () => void
  onDone: () => void
}>) {
  const { t } = useTranslation('common')
  return (
    <ConfirmDialog
      open={isBorrowedKeyConflict(disconnect.error)}
      onOpenChange={(open) => {
        if (open) return
        disconnect.reset()
        onClose()
      }}
      tone="destructive"
      title={t('forceAction.disconnectTitle', { name: label })}
      description={disconnect.error?.message}
      confirmLabel={t('forceAction.disconnect')}
      pending={disconnect.isPending}
      onConfirm={() => {
        disconnect.mutate({ provider, force: true }, { onSuccess: onDone })
      }}
    />
  )
}

// ref: 677cf2bd25ab
