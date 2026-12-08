import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { DomainDnsCheck } from '../DomainDnsCheck'
import { certificatesQueryOptions } from '../../queries/certificates'
import { certTruth } from '../../lib/certTruth'
import { CertTruthBadge } from '../CertTruthBadge'
import { GetCertificateButton } from '../GetCertificateButton'
import { RenewCertificateButton } from '../RenewCertificateButton'
import type { DomainPolicies } from '../../queries/domainPolicyTypes'
import type { DomainFix } from './domainSearch'
import { FixTarget } from './FixTarget'
import { DomainCutoverCard } from '../domains/DomainCutoverCard'
import { DomainRollbackStrip } from '../domains/DomainRollbackStrip'
import { PreviewPanel, Section } from './PolicyShared'
import { formatDate } from '@/lib/formatDate'

const SECTIONS = ['redirects', 'geo', 'headers', 'cache', 'forwarders'] as const

export function OverviewTab({
  app,
  domain,
  policies,
  fix,
}: {
  app: string
  domain: string
  policies: DomainPolicies
  fix?: DomainFix
}) {
  const { t } = useTranslation('domainPolicies')
  const { data: certs } = useQuery(certificatesQueryOptions())
  const cert = certs?.find((c) => c.domain === domain)

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Section title={t('overview.statusTitle')}>
        <ul className="flex flex-wrap gap-2">
          {SECTIONS.map((s) => (
            <li key={s}>
              <Badge variant={policies.updated_at[s] ? 'success' : 'muted'}>
                {t(`tabs.${s}`)}:{' '}
                {policies.updated_at[s]
                  ? t('overview.custom')
                  : t('overview.default')}
              </Badge>
            </li>
          ))}
        </ul>
        <p className="text-xs text-muted-foreground">
          {policies.tls_real ? t('overview.tlsReal') : t('overview.tlsNotReal')}
        </p>
        {(policies.warnings ?? []).map((w) => (
          <Alert key={w}>
            <AlertDescription>{w}</AlertDescription>
          </Alert>
        ))}
      </Section>
      <Section title={t('overview.certTitle')}>
        {cert ? (
          <div className="space-y-1 text-sm">
            <CertTruthBadge cert={cert} />
            <p className="text-xs text-muted-foreground">
              {t('overview.certDetail', {
                issuer: cert.issuer ?? cert.source,
                until: formatDate(new Date(cert.not_after)),
              })}
            </p>
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('overview.noCert')}
          </p>
        )}
        <div className="mt-2">
          <FixTarget active={fix === 'renew'}>
            {certTruth(cert).wantsRealCert ? (
              <GetCertificateButton domain={domain} />
            ) : cert ? (
              <RenewCertificateButton appName={app} domain={domain} />
            ) : null}
          </FixTarget>
        </div>
      </Section>
      <Section title={t('overview.dnsTitle')}>
        <FixTarget active={fix === 'dns'}>
          <DomainDnsCheck appName={app} domain={domain} />
        </FixTarget>
        <DomainRollbackStrip domain={domain} />
      </Section>
      <Section title={t('cutover.title', { ns: 'domains' })}>
        <DomainCutoverCard domain={domain} />
      </Section>
      <PreviewPanel steps={policies.preview} loading={false} />
    </div>
  )
}
