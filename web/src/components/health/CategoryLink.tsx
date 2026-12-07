import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'

// Where each readiness area is actually fixed.
const TARGET = {
  deploy: '/apps/$name/deploys',
  security: '/apps/$name/domains',
  resilience: '/apps/$name/volumes',
  observability: '/apps/$name/alerts',
} as const

export function CategoryLink({
  app,
  category,
}: Readonly<{ app: string; category: string }>) {
  const { t } = useTranslation('settingsKit')
  const to = TARGET[category as keyof typeof TARGET]
  if (!to) return null
  return (
    <Link
      to={to}
      params={{ name: app }}
      className={buttonVariants({ variant: 'outline', size: 'sm' })}
    >
      {t('healthPage.action.open')}
    </Link>
  )
}

// ref: 792720147e07
