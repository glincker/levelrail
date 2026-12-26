import { useTranslation } from 'react-i18next'
import { formatDateTime } from '@/lib/formatDate'
import type { DeployApprovalResource } from '../../types/deployApproval'

// Pending rows say when they lapse; decided rows say who decided and why.
export function ApprovalDecisionNote({
  approval,
}: Readonly<{ approval: DeployApprovalResource }>) {
  const { t } = useTranslation('riskyApprovals')
  if (approval.status === 'pending') {
    return (
      <span className="text-xs text-muted-foreground">
        {t('queue.expires', {
          time: formatDateTime(new Date(approval.expires_at)),
        })}
      </span>
    )
  }
  if (!approval.decided_at) return null
  return (
    <span className="flex flex-col text-xs text-muted-foreground">
      <span>
        {t('queue.decidedBy', {
          name: approval.approved_by_name ?? t('queue.unknownDecider'),
        })}
      </span>
      {approval.status === 'rejected' && approval.reason ? (
        <span className="break-words">
          {t('queue.reason', { reason: approval.reason })}
        </span>
      ) : null}
    </span>
  )
}

// ref: 6b82d0cc721e
