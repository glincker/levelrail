import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ApiErrorAlert } from './ApiErrorAlert'

// A failed page or panel load: what failed, why, and a way to try again.
export function LoadError({
  title,
  error,
  onRetry,
}: {
  title?: string
  error: unknown
  onRetry: () => void
}) {
  const { t } = useTranslation('common')
  return (
    <div className="space-y-2">
      {title ? <p className="text-sm font-medium">{title}</p> : null}
      <ApiErrorAlert error={error} onFixed={onRetry} />
      <Button type="button" size="sm" variant="outline" onClick={onRetry}>
        {t('routeError.unreachable.retry')}
      </Button>
    </div>
  )
}

// ref: 7905b947def9
