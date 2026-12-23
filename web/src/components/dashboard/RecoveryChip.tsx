import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import { ProtectPlanDialog } from '../backups/ProtectPlanDialog'
import { FIX_TONE } from './fixTone'
import { useRecoveryWarning } from './useRecoveryState'

/** RecoveryChip is the one button that closes the recovery gap: fix in place, add a target, or open Backups. */
export function RecoveryChip() {
  const { t } = useTranslation('recovery')
  const warning = useRecoveryWarning()
  const targets = useBackupTargetsOptional()
  const [fixing, setFixing] = useState(false)
  if (!warning) return null
  // Same rule as the full card: a plan needs a target, so without one go add it.
  const canFix = warning.state === 'gaps' && warning.gaps > 0
  const noTarget = targets.data?.length === 0
  if (!canFix || noTarget) {
    return (
      <Button
        size="sm"
        variant="outline"
        className={FIX_TONE.warning}
        nativeButton={false}
        render={<Link to={canFix ? '/settings/backup-targets' : '/backups'} />}
      >
        {t(canFix ? 'action.addTarget' : 'action.setUp')}
      </Button>
    )
  }
  return (
    <>
      <Button
        size="sm"
        variant="outline"
        className={FIX_TONE.warning}
        onClick={() => {
          setFixing(true)
        }}
      >
        {t('action.fix')}
      </Button>
      {fixing ? (
        <ProtectPlanDialog
          onClose={() => {
            setFixing(false)
          }}
        />
      ) : null}
    </>
  )
}

// ref: a80b7473bb97
