import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TrustedCaPanel } from '../../components/certificates/TrustedCaPanel'
import { DomainsTabs } from '../../components/domains/DomainsTabs'
import { PageTemplate } from '../../components/shell/PageTemplate'

export const Route = createFileRoute('/domains/trusted-cas')({
  component: TrustedCasPage,
})

function TrustedCasPage() {
  const { t } = useTranslation('trustedCas')
  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      helpPath="/domain-certificates"
      tabs={<DomainsTabs active="certificates" />}
    >
      <TrustedCaPanel />
    </PageTemplate>
  )
}

// ref: 5e12f8e9e59a
