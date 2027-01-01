import { Suspense, lazy } from 'react'
import { ResourceLabelsCard } from '../../ResourceLabelsCard'
import { useApp } from '../../../queries/apps'
import { useDeployProgress } from '../../../hooks/useDeployProgress'
import { AppActionsCard } from '../../actions/AppActionsCard'
import { BuildQueueBanner } from '../../buildQueue/BuildQueueBanner'
import { OverviewPage } from '../../overview/OverviewPage'
import { SleepOverviewRow } from '../../sleep/SleepOverviewRow'
import { AppEdgeCard } from '../../apps/AppEdgeCard'
import { RestoreProofCard } from '../../apps/RestoreProofCard'
import { SinceHealthyCard } from '../../apps/SinceHealthyCard'
import { ManagedByStackPanel } from '../../apps/ManagedByStackPanel'
import { AppHelpersCard } from '../../apps/AppHelpersCard'
import { OomHintCard } from '../../apps/OomHintCard'
import { LaunchSuccessCard } from '../../apps/LaunchSuccessCard'
import { NextStepsRow } from '../../apps/NextStepsRow'
import { PendingChangesNotice } from '../../apps/PendingChangesNotice'
import { AppDriftBadge } from '../../apps/AppDriftBadge'
import { TemplateUpgradeBadge } from '../../apps/TemplateUpgradeBadge'
import { AppLinksPanel } from '../../apps/links/AppLinksPanel'
import { OfficeHoursPanel } from '../../apps/officehours/OfficeHoursPanel'
import { PanelHost } from '../../plugins/PanelHost'
import { AppIconPicker } from '../AppIconPicker'
import { MoreSection } from '../../overview/MoreSection'
import { UpstreamHttpsNotice } from '../../UpstreamHttpsNotice'
import { Skeleton } from '@/components/ui/skeleton'

// These sections render nothing in many setups, so they load as their own
// chunks and run their queries only once the chunk arrives.
const AppResourceTree = lazy(() =>
  import('../../apps/AppResourceTree').then((m) => ({
    default: m.AppResourceTree,
  })),
)
const AppReleases = lazy(() =>
  import('../../apps/AppReleases').then((m) => ({
    default: m.AppReleases,
  })),
)
const AppAnalysis = lazy(() =>
  import('../../apps/AppAnalysis').then((m) => ({
    default: m.AppAnalysis,
  })),
)

const AppBackingServices = lazy(() =>
  import('../../apps/backing/AppBackingServices').then((m) => ({
    default: m.AppBackingServices,
  })),
)
const AppCloudflareCard = lazy(() => import('../../apps/AppCloudflareCard'))
const KafkaViewPanel = lazy(() => import('../../apps/KafkaViewPanel'))
const ResourceNotesCard = lazy(() =>
  import('../../apps/ResourceNotesCard').then((m) => ({
    default: m.ResourceNotesCard,
  })),
)
const NextStatusCard = lazy(() =>
  import('../../apps/NextStatusCard').then((m) => ({
    default: m.NextStatusCard,
  })),
)

export function OverviewTab({ name }: { name: string }) {
  const { data: app } = useApp(name)
  const { attempts, conditions } = useDeployProgress(name)
  return (
    <div className="@container space-y-6">
      <BuildQueueBanner />
      <ManagedByStackPanel stack={app.managed_by_stack} />
      <PendingChangesNotice appName={name} />
      <TemplateUpgradeBadge appName={name} />
      <UpstreamHttpsNotice appName={name} />
      <OomHintCard appName={name} />
      <AppHelpersCard appName={name} />
      <LaunchSuccessCard app={app} attempts={attempts} />
      <NextStepsRow app={app} attempts={attempts} />
      {/* Always renders and sits above the hero, so hold its height while the chunk loads. */}
      <Suspense fallback={<Skeleton className="h-12 w-full rounded-xl" />}>
        <AppBackingServices app={app} />
      </Suspense>
      {/* Identity and Restart lead on phones: the drift check and sleep promo follow the body. */}
      <OverviewPage app={app} conditions={conditions} attempts={attempts} />
      <AppActionsCard appName={name} />
      <AppDriftBadge appName={name} />
      <AppEdgeCard appName={name} />
      <RestoreProofCard appName={name} />
      <SinceHealthyCard appName={name} />
      <SleepOverviewRow appName={name} />
      <Suspense fallback={null}>
        <NextStatusCard app={app} />
        <AppReleases appName={name} />
        <AppAnalysis appName={name} />
        <AppCloudflareCard appId={name} />
      </Suspense>
      {app.template_id === 'kafka-cluster' ? (
        <Suspense fallback={null}>
          <KafkaViewPanel appName={name} />
        </Suspense>
      ) : null}
      <PanelHost slot="app-detail" appId={name} />
      <MoreSection>
        <Suspense fallback={null}>
          <AppResourceTree app={app} conditions={conditions} />
          <ResourceNotesCard path="apps" name={name} />
        </Suspense>
        <div className="grid grid-cols-1 gap-6 @3xl:grid-cols-2">
          <AppLinksPanel appName={name} />
          <OfficeHoursPanel appName={name} />
        </div>
        <AppIconPicker app={app} />
        <ResourceLabelsCard path="apps" name={name} />
      </MoreSection>
    </div>
  )
}

// ref: a9cf3cc904ea
