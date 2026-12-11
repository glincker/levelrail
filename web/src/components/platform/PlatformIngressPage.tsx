import { useSuspenseQuery } from '@tanstack/react-query'
import { certificatesQueryOptions } from '../../queries/certificates'
import { ingressSettingsQueryOptions } from '../../queries/domains'
import { PLATFORM_ANCHORS } from '../../lib/platformSettingsIndex'
import { IngressConnectivityCard } from '../IngressConnectivityCard'
import { DdnsSettingsCard } from '../DdnsSettingsCard'
import { IngressEdgeCard } from '../IngressEdgeCard'
import { IngressSettingsCard } from '../IngressSettingsCard'
import { ReverseProxyGuideCard } from '../ReverseProxyGuideCard'
import { PreviewDomainCard, PREVIEW_DOMAIN_ANCHOR } from './PreviewDomainCard'
import { LanDomainCard, LAN_DOMAIN_ANCHOR } from './LanDomainCard'
import { PlatformCardSection } from './PlatformCardSection'

export function PlatformIngressPage() {
  const { data: settings } = useSuspenseQuery(ingressSettingsQueryOptions())
  const { data: certificates } = useSuspenseQuery(certificatesQueryOptions())
  const primaryCert = settings.primary_domain
    ? certificates.find((c) => c.domain === settings.primary_domain)
    : undefined
  return (
    <>
      <PlatformCardSection anchor={PLATFORM_ANCHORS.ingressSettings}>
        <IngressSettingsCard settings={settings} primaryCert={primaryCert} />
      </PlatformCardSection>
      <PlatformCardSection anchor={PREVIEW_DOMAIN_ANCHOR}>
        <PreviewDomainCard />
      </PlatformCardSection>
      <PlatformCardSection anchor={LAN_DOMAIN_ANCHOR}>
        <LanDomainCard />
      </PlatformCardSection>
      <PlatformCardSection anchor={PLATFORM_ANCHORS.ddns}>
        <DdnsSettingsCard />
      </PlatformCardSection>
      <PlatformCardSection anchor={PLATFORM_ANCHORS.ingressEdge}>
        <IngressEdgeCard />
      </PlatformCardSection>
      <PlatformCardSection anchor={PLATFORM_ANCHORS.connectivity}>
        <IngressConnectivityCard />
      </PlatformCardSection>
      <PlatformCardSection anchor={PLATFORM_ANCHORS.reverseProxy}>
        <ReverseProxyGuideCard />
      </PlatformCardSection>
    </>
  )
}
