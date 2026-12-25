import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { useEventWebhookIntake } from '../../queries/webhookCatchup'

export default function DroppedEvents() {
  const { t } = useTranslation('webhookCatchup')
  const { data } = useEventWebhookIntake()
  if (!data || data.dropped === 0) return null
  return (
    <Banner variant="warning" title={t('dropped', { count: data.dropped })} />
  )
}

// ref: 4a6e7eb47903
