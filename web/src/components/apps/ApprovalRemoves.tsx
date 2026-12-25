import { useTranslation } from 'react-i18next'
import type { DeployApprovalResource } from '../../types/deployApproval'

/** What approving a parked delete also removes, so nobody releases it unseen. */
export function ApprovalRemoves({
  approval,
  named = false,
}: Readonly<{
  approval?: Pick<DeployApprovalResource, 'action' | 'also_removes'>
  /** Say "delete" first, where nothing beside it does. */
  named?: boolean
}>) {
  const { t } = useTranslation('lifecycle')
  const { t: tDeploys } = useTranslation('deploys')
  if (approval?.action !== 'delete_app') return null
  const kinds = approval.also_removes ?? []
  return (
    <span className="block text-xs text-muted-foreground">
      {named ? (
        <span className="block font-medium text-destructive">
          {tDeploys('approvalPrompt.change.delete_app')}
        </span>
      ) : null}
      {kinds.length > 0 ? (
        <span className="block font-medium text-foreground">
          {t('removal.approvalRemoves', {
            items: kinds.map((k) => t(`removal.kind.${k}`)).join(', '),
          })}
        </span>
      ) : null}
      {t('removal.approvalKeepsData')}
    </span>
  )
}

// ref: 624b061289ee
