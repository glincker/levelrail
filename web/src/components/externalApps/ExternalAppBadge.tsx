import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'

/** Links a container to the external app it belongs to. */
export function ExternalAppBadge({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('externalApps')
  return (
    <Link to="/external-apps/$name" params={{ name }}>
      <Badge variant="info">{t('badge', { name })}</Badge>
    </Link>
  )
}
