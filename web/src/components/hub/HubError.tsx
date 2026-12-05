import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'

export function HubError({
  message,
  onRetry,
}: Readonly<{ message: string; onRetry: () => void }>) {
  const { t } = useTranslation('hub')
  return (
    <EmptyState
      icon={<CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />}
      title={t('error.title')}
      description={message}
      action={
        <Button variant="outline" onClick={onRetry}>
          {t('retry')}
        </Button>
      }
    />
  )
}

// ref: f2534fe2650a
