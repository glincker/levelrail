import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  deployApprovalKeys,
  fetchDeployApprovals,
} from '../../queries/deployApprovals'
import { pollUnlessMissing } from '../../lib/pollUnlessMissing'
import { DeployApprovalNotice } from '../PendingDeployApprovalBanner'

// Requests held by this environment's protection, decided where the operator is looking.
export function EnvironmentApprovals({
  environmentId,
}: Readonly<{ environmentId: string }>) {
  const { t } = useTranslation('deploys')
  const pending = useQuery({
    queryKey: deployApprovalKeys.list('pending', undefined, environmentId),
    queryFn: () => fetchDeployApprovals('pending', undefined, environmentId),
    refetchInterval: pollUnlessMissing(30_000, 'deploys'),
  })
  if (!pending.data?.length) return null
  return (
    <section aria-label={t('approvalBanner.listTitle')} className="space-y-2">
      <h2 className="text-sm font-medium">{t('approvalBanner.listTitle')}</h2>
      {pending.data.map((approval) => (
        <DeployApprovalNotice key={approval.id} approval={approval} showApp />
      ))}
    </section>
  )
}

// ref: e2b28dab9e37
