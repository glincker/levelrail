import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { policyQueryOptions } from '../../queries/upgradeSchedule'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { ServerZonePlan } from '../settings/ServerZonePlan'

/** TimezoneStep asks which zone this server keeps, starting from the browser's. */
export default function TimezoneStep() {
  const { t } = useTranslation('onboarding')
  const policy = useQuery(policyQueryOptions())
  if (policy.error)
    return (
      <div className="space-y-3">
        <ApiErrorAlert error={policy.error} />
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void policy.refetch()}
        >
          {t('errors.retry')}
        </Button>
      </div>
    )
  // The policy reads as null for anyone who may not change it.
  if (policy.data === null) return null
  if (!policy.data)
    return <Skeleton aria-hidden="true" className="h-64 w-full rounded-2xl" />
  return (
    <ServerZonePlan key={policy.data.updated_at ?? ''} policy={policy.data} />
  )
}

// ref: c91697f1dff0
