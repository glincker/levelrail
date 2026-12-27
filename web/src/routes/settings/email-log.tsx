import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowLeftGlassIcon, FileSearchGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { buttonVariants } from '@/components/ui/button'
import { EmailDeliveryLog } from '../../components/email/EmailDeliveryLog'

export const Route = createFileRoute('/settings/email-log')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { status?: 'sent' | 'failed' | 'bounced' } => {
    const status = (['sent', 'failed', 'bounced'] as const).find(
      (s) => s === search.status,
    )
    return status ? { status } : {}
  },
  component: EmailLogPage,
})

function EmailLogPage() {
  const { t } = useTranslation('settingsEmail')
  const { status } = Route.useSearch()
  return (
    <PageTemplate
      icon={<FileSearchGlassIcon size="1.4em" />}
      eyebrow={t('emailPage.eyebrow')}
      title={t('emailDelivery.log.title')}
      description={t('emailDelivery.log.description')}
      helpPath="/email-notifications"
      helpLabel={t('emailPage.help')}
      actions={
        <Link
          to="/settings/email"
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          <ArrowLeftGlassIcon className="size-5" aria-hidden="true" />
          {t('emailDelivery.log.back')}
        </Link>
      }
    >
      <EmailDeliveryLog key={status ?? ''} initialStatus={status} />
    </PageTemplate>
  )
}
