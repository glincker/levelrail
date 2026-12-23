import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TargetSetupForm } from '../backups/TargetSetupForm'
import { CreateNotificationChannelDialog } from '../CreateNotificationChannelDialog'

/** BackupsStep reuses the backup storage form and the alert channel dialog. */
export default function BackupsStep() {
  const { t } = useTranslation('onboarding')
  const [saved, setSaved] = useState(false)
  return (
    <div className="space-y-4">
      {saved ? (
        <p role="status" className="text-sm">
          {t('backups.saved')}
        </p>
      ) : (
        <TargetSetupForm onCreated={() => setSaved(true)} />
      )}
      <div className="space-y-2">
        <p className="text-sm text-muted-foreground">{t('backups.notify')}</p>
        <CreateNotificationChannelDialog />
      </div>
    </div>
  )
}

// ref: 4622c7a361e3
