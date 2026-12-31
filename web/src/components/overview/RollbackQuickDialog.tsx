import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useRollbackAttempt } from '../../hooks/useRollbackAttempt'
import { releaseLabel } from '../../lib/releaseLabel'
import { useApp } from '../../queries/apps'
import { useProtectedEnvironment } from '../../queries/environments'
import type { DeployAttempt } from '../../types/deployAttempt'
import { ProtectedDeployNotice } from '../deploy/ProtectedDeployNotice'
import { RollbackImpactPanel } from '../RollbackImpactPanel'

/** Confirms a rollback in place, so the overview needs no detour to the history page. */
export default function RollbackQuickDialog({
  appName,
  attempt,
  onClose,
}: Readonly<{
  appName: string
  attempt: DeployAttempt
  onClose: () => void
}>) {
  const { t } = useTranslation('deploySafety')
  const { data: app } = useApp(appName)
  const protectedEnv = useProtectedEnvironment(app)
  const [ack, setAck] = useState(false)
  const [schemaBlocked, setSchemaBlocked] = useState(false)
  const { rollback, blocked, pending } = useRollbackAttempt(
    appName,
    protectedEnv,
    ack,
  )
  const ref = releaseLabel(attempt)
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => {
        if (!open && !pending) onClose()
      }}
      title={t('rollbackConfirm.title', { ref })}
      description={t('rollbackConfirm.description')}
      consequences={[t('rollbackConfirm.consequence', { ref })]}
      confirmLabel={t('rollbackConfirm.confirm')}
      tone="destructive"
      confirmDisabled={blocked || schemaBlocked}
      onConfirm={() => {
        // Unmounting first would drop the result callbacks, so close once settled.
        rollback(attempt, { onSettled: onClose })
      }}
    >
      {protectedEnv?.protected ? (
        <ProtectedDeployNotice
          environmentName={protectedEnv.name}
          acknowledged={ack}
          onAcknowledgedChange={setAck}
        />
      ) : null}
      <RollbackImpactPanel
        onBlockedChange={setSchemaBlocked}
        appName={appName}
        targetDeployId={attempt.id}
        enabled
      />
    </ConfirmDialog>
  )
}
