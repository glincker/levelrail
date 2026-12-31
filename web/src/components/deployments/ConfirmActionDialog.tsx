import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { RollbackImpactPanel } from '../RollbackImpactPanel'
import type { PendingAction } from '../../hooks/useDeploymentActions'
import { confirmCopy } from '../../lib/deploymentConfirmCopy'

export interface ConfirmActionDialogProps {
  action: PendingAction | null
  busy: boolean
  onConfirm: () => void
  onDismiss: () => void
}

export function ConfirmActionDialog({
  action,
  busy,
  onConfirm,
  onDismiss,
}: ConfirmActionDialogProps) {
  const { t } = useTranslation('panelCopy')
  const [schemaBlocked, setSchemaBlocked] = useState(false)
  const copy = action ? confirmCopy(action) : null
  return (
    <ModalShell
      open={action !== null}
      onOpenChange={(o) => {
        if (!o) onDismiss()
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        {copy && (
          <>
            <ModalHeader>
              <DialogTitle>{copy.title}</DialogTitle>
              <DialogDescription className="break-all">
                {copy.description}
              </DialogDescription>
            </ModalHeader>
            {action?.kind === 'rollback' && (
              <RollbackImpactPanel
                onBlockedChange={setSchemaBlocked}
                appName={action.deployment.app}
                targetDeployId={action.deployment.id}
                enabled
              />
            )}
            <ModalFooter>
              <Button variant="outline" onClick={onDismiss} disabled={busy}>
                {t('confirm.keep')}
              </Button>
              <Button
                variant={copy.danger ? 'destructive' : 'default'}
                onClick={onConfirm}
                disabled={busy || schemaBlocked}
              >
                {copy.confirm}
              </Button>
            </ModalFooter>
          </>
        )}
      </div>
    </ModalShell>
  )
}
