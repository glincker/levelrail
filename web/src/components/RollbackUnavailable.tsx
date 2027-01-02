import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

// Shown where the rollback action would be when its targets cannot be read.
export function RollbackUnavailable({
  onRetry,
  className,
}: {
  onRetry: () => void
  className?: string
}) {
  const { t } = useTranslation('deploySafety')
  const { t: tc } = useTranslation('common')
  return (
    <div
      role="alert"
      className={cn('flex flex-wrap items-center gap-2 text-sm', className)}
    >
      <span className="text-tone-warning">{t('targets.unavailable')}</span>
      <Button type="button" size="sm" variant="outline" onClick={onRetry}>
        {tc('routeError.unreachable.retry')}
      </Button>
    </div>
  )
}

// ref: 4351e6277787
