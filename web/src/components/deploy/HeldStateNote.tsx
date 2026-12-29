import { useTranslation } from 'react-i18next'
import { isAgentHeld } from '../../lib/agentOperator'
import type { DeployApprovalResource } from '../../types/deployApproval'

/** What the server's state check does not cover on a pending agent hold. */
export function HeldStateNote({
  approval,
}: Readonly<{ approval: DeployApprovalResource }>) {
  // Loaded even when nothing shows: a stale refusal is worded from this namespace.
  const { t } = useTranslation('riskyApprovals')
  if (!isAgentHeld(approval) || approval.status !== 'pending') return null
  if (approval.state_digest) return null
  return (
    <span className="block text-sm text-muted-foreground">
      {t('stale.noState')}
    </span>
  )
}

// ref: 39a4d0ebfe4d
