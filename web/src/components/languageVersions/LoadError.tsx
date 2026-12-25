import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

export function LoadError({
  message,
  onRetry,
}: {
  message: string
  onRetry: () => void
}) {
  const { t } = useTranslation('languageVersions')
  return (
    <div role="alert" className="flex flex-wrap items-center gap-2 text-sm">
      <p className="min-w-0 break-words text-destructive">
        {t('error.load', { message })}
      </p>
      <Button size="sm" variant="outline" onClick={onRetry}>
        {t('error.retry')}
      </Button>
    </div>
  )
}

// ref: 2b431823b952
