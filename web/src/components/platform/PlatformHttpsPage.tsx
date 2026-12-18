import { CertificatesCard } from '../settings/CertificatesCard'
import { DashboardCertStatus } from '../certificates/DashboardCertStatus'
import { EnableHttpsCard } from '../EnableHttpsCard'
import { PLATFORM_ANCHORS } from '../../lib/platformSettingsIndex'
import { PlatformCardSection } from './PlatformCardSection'

export function PlatformHttpsPage() {
  return (
    <>
      <PlatformCardSection anchor={PLATFORM_ANCHORS.enableHttps}>
        <div className="space-y-3">
          <DashboardCertStatus />
          <EnableHttpsCard />
        </div>
      </PlatformCardSection>
      <PlatformCardSection anchor={PLATFORM_ANCHORS.certificates}>
        <CertificatesCard />
      </PlatformCardSection>
    </>
  )
}
