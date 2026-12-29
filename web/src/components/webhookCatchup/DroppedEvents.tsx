import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { ApiError } from '../../lib/apiError'
import { LoadError } from '../LoadError'
import { useEventWebhookIntake } from '../../queries/webhookCatchup'

export default function DroppedEvents() {
  const { t } = useTranslation('webhookCatchup')
  const { data, error, refetch } = useEventWebhookIntake()
  if (!data && error) {
    if (error instanceof ApiError && [403, 404, 501].includes(error.status)) {
      return null
    }
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (!data || data.dropped === 0) return null
  return (
    <Banner variant="warning" title={t('dropped', { count: data.dropped })} />
  )
}

// ref: 4a6e7eb47903
