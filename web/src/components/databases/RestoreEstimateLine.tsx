import { useTranslation } from 'react-i18next'
import { useRestoreEstimate } from '../../queries/databaseInsights'

export function RestoreEstimateLine({
  databaseName,
}: {
  databaseName: string
}) {
  const { t } = useTranslation('databaseInsights')
  const { data } = useRestoreEstimate(databaseName)
  if (!data) return null
  if (!data.known || data.median_seconds === undefined) {
    return (
      <p className="text-sm text-muted-foreground">{t('estimate.unknown')}</p>
    )
  }
  const seconds = data.median_seconds
  return (
    <p className="text-sm text-muted-foreground">
      {seconds < 60
        ? t('estimate.seconds', { value: seconds, samples: data.samples })
        : t('estimate.minutes', {
            value: Math.round(seconds / 60),
            samples: data.samples,
          })}
    </p>
  )
}
