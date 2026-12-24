import { createFileRoute } from '@tanstack/react-router'
import { deployAttemptsQueryOptions } from '../../../queries/deployAttempts'
import { pendingChangesQueryOptions } from '../../../queries/appTimeline'
import { appSleepQueryOptions } from '../../../queries/appSleep'
import { resourceRecommendationQueryOptions } from '../../../queries/resourceRecommendation'
import { appEdgeQueryOptions } from '../../../queries/appEdge'
import { appUrlsQueryOptions } from '../../../queries/appUrls'
import { alertRuleListQueryOptions } from '../../../queries/alerts'
import { buildQueueOptions } from '../../../queries/buildQueue'
import { restoreProofQueryOptions } from '../../../queries/restoreProof'
import { templateUpgradePlanQueryOptions } from '../../../queries/templateUpgrade'
import { appLinksQueryOptions } from '../../../components/apps/links/useAppLinks'
import { OverviewTab } from '../../../components/apps/tabs/OverviewTab'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'

// The loader primes deploy attempts (same query the Deploys tab uses); app
// and conditions come from the cache the parent layout route already primed.
export const Route = createFileRoute('/apps/$name/overview')({
  loader: ({ context: { queryClient }, params: { name } }) => {
    // Cards below the hero fetch by app name alone: start them now, not after mount.
    void queryClient.prefetchQuery(pendingChangesQueryOptions(name))
    void queryClient.prefetchQuery(appSleepQueryOptions(name))
    void queryClient.prefetchQuery(resourceRecommendationQueryOptions(name))
    void queryClient.prefetchQuery(templateUpgradePlanQueryOptions(name))
    void queryClient.prefetchQuery(appEdgeQueryOptions(name))
    void queryClient.prefetchQuery(appUrlsQueryOptions(name))
    void queryClient.prefetchQuery(alertRuleListQueryOptions(name))
    void queryClient.prefetchQuery(restoreProofQueryOptions(name, false))
    void queryClient.prefetchQuery(appLinksQueryOptions(name))
    void queryClient.prefetchQuery(buildQueueOptions())
    return queryClient.ensureQueryData(deployAttemptsQueryOptions(name))
  },
  component: OverviewSection,
  pendingComponent: AppOverviewSkeleton,
})

function OverviewSection() {
  const { name } = Route.useParams()
  return <OverviewTab name={name} />
}

// Mirrors OverviewPage (hero with four facts, then main column and rail) so nothing jumps.
function AppOverviewSkeleton() {
  return (
    <div className="@container space-y-4" aria-hidden="true">
      <Card size="sm">
        <CardContent className="space-y-3">
          <div className="flex items-center justify-between gap-3">
            <Skeleton className="h-8 w-48" />
            <Skeleton className="h-9 w-32 rounded-md" />
          </div>
          <Skeleton className="h-4 w-64" />
          <div className="grid grid-cols-1 gap-2 @md:grid-cols-2 @4xl:grid-cols-4">
            {Array.from({ length: 4 }, (_, i) => (
              <Skeleton key={i} className="h-20 w-full" />
            ))}
          </div>
        </CardContent>
      </Card>
      <div className="grid grid-cols-1 gap-4 @3xl:grid-cols-[minmax(0,1.85fr)_minmax(0,1fr)]">
        <div className="space-y-4">
          <Skeleton className="h-56 w-full" />
          <Skeleton className="h-40 w-full" />
        </div>
        <div className="space-y-4">
          <Skeleton className="h-32 w-full" />
          <Skeleton className="h-48 w-full" />
        </div>
      </div>
    </div>
  )
}
