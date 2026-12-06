import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type { RollbackTarget, RollbackTargetState } from '../types/deployGate'

const VARIANT = {
  protected: 'success',
  unprotected: 'muted',
  gone: 'destructive',
} as const

function isShown(state: RollbackTargetState): state is keyof typeof VARIANT {
  return state in VARIANT
}

/** RollbackTargetBadge says whether a deploy's rollback image is protected, unprotected or gone. */
export function RollbackTargetBadge({ target }: { target?: RollbackTarget }) {
  const { t } = useTranslation('deploySafety')
  if (!target?.state || !isShown(target.state)) return null
  return (
    <Badge
      variant={VARIANT[target.state]}
      className="shrink-0"
      title={target.reason ?? t(`rollbackImage.${target.state}Hint`)}
    >
      {t(`rollbackImage.${target.state}`)}
    </Badge>
  )
}

// ref: 0206995d988a
