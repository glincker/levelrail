import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { OwnCertPanel } from '../../components/certificates/OwnCertPanel'
import { DomainsTabs } from '../../components/domains/DomainsTabs'
import { PageTemplate } from '../../components/shell/PageTemplate'

export const Route = createFileRoute('/domains/own-certificates')({
  component: OwnCertificatesPage,
})

function OwnCertificatesPage() {
  const { t } = useTranslation('ownCerts')
  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      helpPath="/domain-certificates"
      tabs={<DomainsTabs active="certificates" />}
    >
      <OwnCertPanel />
    </PageTemplate>
  )
}

// ref: e457431bd700
