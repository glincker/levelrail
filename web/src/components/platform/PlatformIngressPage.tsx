import { lazy, Suspense } from 'react'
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
import { AcmeBlockedNotice } from '../AcmeBlockedNotice'
import { SettingsPanelGrid } from '../settingsKit/settingsPage'

const LanDnsCard = lazy(() => import('./LanDnsCard'))
const LanNamesCard = lazy(() => import('./LanNamesCard'))

export function PlatformIngressPage() {
  const { data: settings } = useSuspenseQuery(ingressSettingsQueryOptions())
  const { data: certificates } = useSuspenseQuery(certificatesQueryOptions())
  const primaryCert = settings.primary_domain
    ? certificates.find((c) => c.domain === settings.primary_domain)
    : undefined
  return (
    <div className="space-y-3">
      <AcmeBlockedNotice settings={settings} />
      <SettingsPanelGrid>
        <div id={PLATFORM_ANCHORS.ingressSettings} className="contents">
          <IngressSettingsCard settings={settings} primaryCert={primaryCert} />
        </div>
        <section id={PREVIEW_DOMAIN_ANCHOR} className="scroll-mt-28">
          <PreviewDomainCard />
        </section>
        <div id={LAN_DOMAIN_ANCHOR} className="contents">
          <LanDomainCard id={`${LAN_DOMAIN_ANCHOR}-section`} />
        </div>
        <div id="lan-names" className="contents">
          <Suspense fallback={null}>
            <LanNamesCard id="lan-names-section" />
          </Suspense>
        </div>
        <div id="lan-dns" className="contents">
          <Suspense fallback={null}>
            <LanDnsCard id="lan-dns-section" />
          </Suspense>
        </div>
        <div id={PLATFORM_ANCHORS.ddns} className="contents">
          <DdnsSettingsCard id={`${PLATFORM_ANCHORS.ddns}-section`} />
        </div>
        <div id={PLATFORM_ANCHORS.ingressEdge} className="contents">
          <IngressEdgeCard id={`${PLATFORM_ANCHORS.ingressEdge}-section`} />
        </div>
        <div id={PLATFORM_ANCHORS.connectivity} className="contents">
          <IngressConnectivityCard
            id={`${PLATFORM_ANCHORS.connectivity}-section`}
          />
        </div>
        <div id={PLATFORM_ANCHORS.reverseProxy} className="contents">
          <ReverseProxyGuideCard
            id={`${PLATFORM_ANCHORS.reverseProxy}-section`}
          />
        </div>
      </SettingsPanelGrid>
    </div>
  )
}
