import { Suspense, lazy } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { ResourceLabelsCard } from '../../../components/ResourceLabelsCard'
import { useApp } from '../../../queries/apps'
import { deployAttemptsQueryOptions } from '../../../queries/deployAttempts'
import { useDeployProgress } from '../../../hooks/useDeployProgress'
import { AppIconPicker } from '../../../components/apps/AppIconPicker'
import { AppActionsCard } from '../../../components/actions/AppActionsCard'
import { BuildQueueBanner } from '../../../components/buildQueue/BuildQueueBanner'
import { OverviewPage } from '../../../components/overview/OverviewPage'
import { SleepOverviewRow } from '../../../components/sleep/SleepOverviewRow'
import { AppEdgeCard } from '../../../components/apps/AppEdgeCard'
import { RestoreProofCard } from '../../../components/apps/RestoreProofCard'
import { ManagedByStackPanel } from '../../../components/apps/ManagedByStackPanel'
import { AppHelpersCard } from '../../../components/apps/AppHelpersCard'
import { OomHintCard } from '../../../components/apps/OomHintCard'
import { LaunchSuccessCard } from '../../../components/apps/LaunchSuccessCard'
import { PendingChangesNotice } from '../../../components/apps/PendingChangesNotice'
import { AppDriftBadge } from '../../../components/apps/AppDriftBadge'
import { TemplateUpgradeBadge } from '../../../components/apps/TemplateUpgradeBadge'
import { AppLinksPanel } from '../../../components/apps/links/AppLinksPanel'
import { OfficeHoursPanel } from '../../../components/apps/officehours/OfficeHoursPanel'
import { PanelHost } from '../../../components/plugins/PanelHost'
import { Skeleton } from '@/components/ui/skeleton'

// These sections render nothing in many setups, so they load as their own
// chunks and run their queries only once the chunk arrives.
const AppResourceTree = lazy(() =>
  import('../../../components/apps/AppResourceTree').then((m) => ({
    default: m.AppResourceTree,
  })),
)
const AppReleases = lazy(() =>
  import('../../../components/apps/AppReleases').then((m) => ({
    default: m.AppReleases,
  })),
)
const AppAnalysis = lazy(() =>
  import('../../../components/apps/AppAnalysis').then((m) => ({
    default: m.AppAnalysis,
  })),
)

const AppCloudflareCard = lazy(
  () => import('../../../components/apps/AppCloudflareCard'),
)
const KafkaViewPanel = lazy(
  () => import('../../../components/apps/KafkaViewPanel'),
)
const ResourceNotesCard = lazy(() =>
  import('../../../components/apps/ResourceNotesCard').then((m) => ({
    default: m.ResourceNotesCard,
  })),
)
const NextStatusCard = lazy(() =>
  import('../../../components/apps/NextStatusCard').then((m) => ({
    default: m.NextStatusCard,
  })),
)

// The loader primes deploy attempts (same query the Deploys tab uses); app
// and conditions come from the cache the parent layout route already primed.
export const Route = createFileRoute('/apps/$name/overview')({
  loader: ({ context: { queryClient }, params: { name } }) =>
    queryClient.ensureQueryData(deployAttemptsQueryOptions(name)),
  component: OverviewSection,
  pendingComponent: AppOverviewSkeleton,
})

function OverviewSection() {
  const { name } = Route.useParams()
  const { data: app } = useApp(name)
  const { attempts, conditions } = useDeployProgress(name)
  return (
    <div className="space-y-6">
      <BuildQueueBanner />
      <ManagedByStackPanel stack={app.managed_by_stack} />
      <PendingChangesNotice appName={name} />
      <TemplateUpgradeBadge appName={name} />
      <AppDriftBadge appName={name} />
      <OomHintCard appName={name} />
      <AppHelpersCard appName={name} />
      <LaunchSuccessCard app={app} attempts={attempts} />
      <SleepOverviewRow appName={name} />
      <OverviewPage app={app} conditions={conditions} attempts={attempts} />
      <AppActionsCard appName={name} />
      <AppEdgeCard appName={name} />
      <RestoreProofCard appName={name} />
      <Suspense fallback={null}>
        <AppResourceTree app={app} conditions={conditions} />
        <NextStatusCard app={app} />
        <AppReleases appName={name} />
        <AppAnalysis appName={name} />
        <AppCloudflareCard appId={name} />
        <ResourceNotesCard path="apps" name={name} />
      </Suspense>
      {app.template_id === 'kafka-cluster' ? (
        <Suspense fallback={null}>
          <KafkaViewPanel appName={name} />
        </Suspense>
      ) : null}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <AppLinksPanel appName={name} />
        <OfficeHoursPanel appName={name} />
      </div>
      <AppIconPicker app={app} />
      <ResourceLabelsCard path="apps" name={name} />
      <PanelHost slot="app-detail" appId={name} />
    </div>
  )
}

// Mirrors OverviewPage's own section order (hero, setup ring, suggestions,
// tile grid, timeline/logs columns, details) so the layout does not jump
// once real data swaps in.
function AppOverviewSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <div className="space-y-4 rounded-2xl border border-border bg-card p-4 sm:p-6">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <Skeleton className="h-8 w-48" />
          <Skeleton className="h-5 w-20 rounded-full" />
        </div>
        <Skeleton className="h-4 w-64" />
        <div className="flex gap-2">
          <Skeleton className="h-9 w-24 rounded-md" />
          <Skeleton className="h-9 w-24 rounded-md" />
        </div>
      </div>

      <Skeleton className="h-2 w-full rounded-full" />

      <div className="space-y-2 rounded-2xl border border-border bg-card p-4">
        <Skeleton className="h-4 w-40" />
        <Skeleton className="h-4 w-full" />
      </div>

      <div className="grid grid-cols-[repeat(auto-fit,minmax(10.5rem,1fr))] gap-3">
        {Array.from({ length: 5 }, (_, i) => (
          <div
            key={i}
            className="space-y-2 rounded-xl border border-border p-3"
          >
            <Skeleton className="h-3 w-16" />
            <Skeleton className="h-6 w-20" />
          </div>
        ))}
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <div className="space-y-3 rounded-2xl border border-border bg-card p-4">
          <Skeleton className="h-4 w-32" />
          {Array.from({ length: 4 }, (_, i) => (
            <Skeleton key={i} className="h-10 w-full" />
          ))}
        </div>
        <div className="space-y-3 rounded-2xl border border-border bg-card p-4">
          <Skeleton className="h-4 w-24" />
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-3 w-full" />
          ))}
        </div>
      </div>

      <div className="space-y-3 rounded-2xl border border-border bg-card p-4">
        <Skeleton className="h-4 w-28" />
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3">
          {Array.from({ length: 6 }, (_, i) => (
            <div key={i} className="space-y-1">
              <Skeleton className="h-3 w-16" />
              <Skeleton className="h-4 w-24" />
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
