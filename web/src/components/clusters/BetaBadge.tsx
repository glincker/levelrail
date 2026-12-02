import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'

// Short stand-in for a long "untested" sentence; the hint keeps the meaning.
export function BetaBadge() {
  const { t } = useTranslation('clusters')
  return (
    <Badge variant="muted" title={t('beta.hint')}>
      {t('beta.label')}
      <span className="sr-only">{`. ${t('beta.hint')}`}</span>
    </Badge>
  )
}
