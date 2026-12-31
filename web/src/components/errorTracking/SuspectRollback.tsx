import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { RotateCcwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { useAbilities } from '../../hooks/useAbilities'
import { useRollbackAttempt } from '../../hooks/useRollbackAttempt'
import { deployAttemptsQueryOptions } from '../../queries/deployAttempts'
import { RollbackImpactPanel } from '../RollbackImpactPanel'

/** Rolls back to the deploy before the likely one, for people who may deploy. */
export function SuspectRollback({
  app,
  previousId,
  label,
}: {
  app: string
  previousId: string
  label: string
}) {
  const { t } = useTranslation('deploySafety')
  const { can } = useAbilities()
  const [schemaBlocked, setSchemaBlocked] = useState(false)
  const { data: attempts } = useQuery(deployAttemptsQueryOptions(app))
  const { rollback, blocked } = useRollbackAttempt(app, undefined, false)
  const target = Array.isArray(attempts)
    ? attempts.find((a) => a.id === previousId)
    : undefined
  if (!can('deploy') || !target) return null

  return (
    <ConfirmAction
      trigger={(open) => (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={blocked}
          onClick={open}
        >
          <RotateCcwGlassIcon className="size-5" data-icon="inline-start" />
          {t('rollbackOffer.button', { ref: label })}
        </Button>
      )}
      title={t('rollbackConfirm.title', { ref: label })}
      description={t('rollbackConfirm.description')}
      consequences={[t('rollbackConfirm.consequence', { ref: label })]}
      confirmLabel={t('rollbackConfirm.confirm')}
      pendingLabel={t('rollbackOffer.pending')}
      pending={blocked}
      confirmDisabled={schemaBlocked}
      onConfirm={(close) => {
        rollback(target, { requireExact: true })
        close()
      }}
    >
      <RollbackImpactPanel
        appName={app}
        targetDeployId={previousId}
        enabled
        onBlockedChange={setSchemaBlocked}
      />
    </ConfirmAction>
  )
}
