import { Suspense } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { useSecretLeaks } from '../../queries/secretLeaks'

// The namespace loads only when there is something to show.
export function SecretLeakBanner({ appName }: { appName: string }) {
  const { data } = useSecretLeaks(appName)
  if (!Array.isArray(data) || data.length === 0) return null
  return (
    <Suspense fallback={null}>
      <LeakNotice appName={appName} count={data.length} />
    </Suspense>
  )
}

function LeakNotice({ appName, count }: { appName: string; count: number }) {
  const { t } = useTranslation('secretLeaks')
  return (
    <Banner
      variant="warning"
      title={t('bannerTitle', { count })}
      action={
        <Link
          to="/apps/$name/environment"
          params={{ name: appName }}
          className="text-sm font-medium underline underline-offset-4"
        >
          {t('review')}
        </Link>
      }
    >
      <p>{t('bannerBody')}</p>
    </Banner>
  )
}

// ref: cc5d55570871
