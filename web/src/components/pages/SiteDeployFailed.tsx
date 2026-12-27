import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import type { PagesSiteDeploy } from '../../queries/pagesSites'

/** Says the newest deploy failed and why, because a published site still reads as live. */
export function SiteDeployFailed({
  deploy,
  children,
}: Readonly<{ deploy: PagesSiteDeploy | undefined; children?: ReactNode }>) {
  const { t } = useTranslation('pagesSites')
  if (deploy?.status !== 'failed') return null
  const text = deploy.error
    ? t('siteLinks.failedReason', { reason: deploy.error })
    : t('siteLinks.failed')
  return (
    <div className="flex w-full min-w-0 items-center gap-2 text-xs text-tone-danger">
      <TruncatedText as="p" text={text} className="relative z-10" />
      {children}
    </div>
  )
}

// ref: 34c659a70028
