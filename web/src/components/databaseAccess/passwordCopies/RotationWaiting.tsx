import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import type { DatabasePasswordRotation } from '../../../queries/databasePasswordRotation'

/** Says that the schedule holds back a rotation, with the way on next to it. */
export default function RotationWaiting({
  reason,
  onReview,
}: Readonly<{
  reason: NonNullable<DatabasePasswordRotation['waiting']>
  onReview: () => void
}>) {
  const { t } = useTranslation('passwordCopies')
  return (
    <Alert>
      <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
        <span>{t(`waiting.${reason}`)}</span>
        <Button size="sm" variant="outline" onClick={onReview}>
          {t('review')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}

// ref: 3b20a34c5da6
