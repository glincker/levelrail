import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'

/** RefusedNote says who can answer 403 or 429 and links where to review it. */
export function RefusedNote({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('trafficDetail')
  return (
    <Alert>
      <AlertTitle>{t('refused.title')}</AlertTitle>
      <AlertDescription className="space-y-1">
        <p>{t('refused.body')}</p>
        <p className="flex flex-wrap gap-x-4 gap-y-1">
          <Link to="/firewall" className="underline underline-offset-4">
            {t('refused.firewall')}
          </Link>
          <Link
            to="/apps/$name/domains"
            params={{ name: app }}
            className="underline underline-offset-4"
          >
            {t('refused.domains')}
          </Link>
        </p>
      </AlertDescription>
    </Alert>
  )
}

// ref: 3fe2e39dfd0d
