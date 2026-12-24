import { useApp } from '../../../queries/apps'
import { AppMaintenanceToggle } from '../../maintenance/AppMaintenanceToggle'
import { DomainAttachButton } from '../../domainAttach/DomainAttachActions'
import { UpstreamHttpsNotice } from '../../UpstreamHttpsNotice'
import { DomainEditor } from '../../DomainEditor'
import { AppIngressLimitsCard } from '../../AppIngressLimitsCard'
import { ShieldRecommendedCard } from '../../ShieldRecommendedCard'
import { showDomainExtras } from '../../../lib/appTabState'
import { PublishSection } from '../../tunnelPublish/PublishSection'
import { AppUrlSource } from '../AppUrlSource'

export function DomainsTab({
  name,
  initialDomain,
  onInitialDomainUsed,
}: {
  name: string
  initialDomain?: string
  onInitialDomainUsed?: () => void
}) {
  const { data: app } = useApp(name)

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <AppMaintenanceToggle appName={name} />
        <DomainAttachButton appId={name} />
      </div>
      <UpstreamHttpsNotice appName={name} />
      <AppUrlSource domains={app.domains} />
      <PublishSection app={name} domains={app.domains} />
      <DomainEditor
        app={app}
        initialDomain={initialDomain}
        onInitialDomainUsed={onInitialDomainUsed}
      />
      {showDomainExtras(app.domains) ? (
        <>
          <ShieldRecommendedCard appName={name} />
          <AppIngressLimitsCard appName={name} />
        </>
      ) : null}
    </div>
  )
}

// ref: f7b658d3efaf
