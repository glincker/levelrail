import { useTranslation } from 'react-i18next'
import type { Tone } from '@/components/kit/tone'
import { StatusBadge } from '@/components/ui/status-badge'
import type { ImageJobStatus } from '@/queries/imageJobs'

const STATUS_TONE: Record<ImageJobStatus, Tone> = {
  starting: 'info',
  running: 'info',
  succeeded: 'success',
  failed: 'danger',
  timed_out: 'danger',
  cancelled: 'neutral',
  interrupted: 'warning',
}

export function ImageJobStatusBadge({ status }: { status: ImageJobStatus }) {
  const { t } = useTranslation('schedules')
  return (
    <StatusBadge
      tone={STATUS_TONE[status]}
      label={t(`imageJobs.status.${status}`)}
    />
  )
}

// ref: 9aafca41242a
