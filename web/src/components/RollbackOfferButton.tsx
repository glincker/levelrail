import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RotateCcwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { useRollbackOffer } from '../hooks/useRollbackOffer'
import { useRollbackAttempt } from '../hooks/useRollbackAttempt'
import { RollbackImpactPanel } from './RollbackImpactPanel'

/**
 * One rollback button for a red app after a deploy. The banner shows it for any
 * failing deploy; a row passes its own id so only that row shows it.
 */
export function RollbackOfferButton({
  appName,
  forDeployId,
  variant = 'default',
}: {
  appName: string
  forDeployId?: string
  variant?: 'default' | 'outline'
}) {
  const { t } = useTranslation('deploySafety')
  const offer = useRollbackOffer(appName)
  const [schemaBlocked, setSchemaBlocked] = useState(false)
  const { rollback, blocked } = useRollbackAttempt(appName, undefined, false)
  if (!offer || (forDeployId && forDeployId !== offer.currentId)) return null

  return (
    <ConfirmAction
      trigger={(open) => (
        <Button
          type="button"
          size="sm"
          variant={variant}
          className="max-sm:min-h-8"
          disabled={blocked}
          onClick={open}
        >
          <RotateCcwGlassIcon className="size-5" data-icon="inline-start" />
          {t('rollbackOffer.button', { ref: offer.label })}
        </Button>
      )}
      title={t('rollbackOffer.title')}
      description={t('rollbackOffer.description')}
      consequences={[t('rollbackOffer.consequence', { ref: offer.label })]}
      confirmLabel={t('rollbackOffer.confirm')}
      pendingLabel={t('rollbackOffer.pending')}
      pending={blocked}
      confirmDisabled={schemaBlocked}
      onConfirm={(close) => {
        rollback(offer.attempt, { requireExact: true })
        close()
      }}
    >
      <RollbackImpactPanel
        onBlockedChange={setSchemaBlocked}
        appName={appName}
        targetDeployId={offer.deployId}
        enabled
      />
    </ConfirmAction>
  )
}

// ref: 275f9066b47b
