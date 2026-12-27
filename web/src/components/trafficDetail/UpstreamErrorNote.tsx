import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'

/** UpstreamErrorNote says what a 502 or 504 means and links the app logs. */
export function UpstreamErrorNote({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('trafficDetail')
  return (
    <Alert>
      <AlertTitle>{t('upstream.title')}</AlertTitle>
      <AlertDescription className="space-y-1">
        <p>{t('upstream.body')}</p>
        <Link
          to="/apps/$name/logs"
          params={{ name: app }}
          search={{ tab: 'live' }}
          className="underline underline-offset-4"
        >
          {t('upstream.logs')}
        </Link>
      </AlertDescription>
    </Alert>
  )
}

// ref: c07258d18ab3
