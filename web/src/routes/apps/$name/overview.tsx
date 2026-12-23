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

// Mirrors OverviewPage's own section order (hero, setup ring, suggestions,
// tile grid, timeline/logs columns, details) so the layout does not jump
// once real data swaps in.
function AppOverviewSkeleton() {
  return (
    <div className="@container space-y-6" aria-hidden="true">
      <Card>
        <CardContent className="space-y-4">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <Skeleton className="h-8 w-48" />
            <Skeleton className="h-5 w-20 rounded-full" />
          </div>
          <Skeleton className="h-4 w-64" />
          <div className="flex gap-2">
            <Skeleton className="h-9 w-24 rounded-md" />
            <Skeleton className="h-9 w-24 rounded-md" />
          </div>
        </CardContent>
      </Card>

      <Skeleton className="h-2 w-full rounded-full" />

      <Card>
        <CardContent className="space-y-2">
          <Skeleton className="h-4 w-40" />
          <Skeleton className="h-4 w-full" />
        </CardContent>
      </Card>

      <div className="grid grid-cols-[repeat(auto-fit,minmax(10.5rem,1fr))] gap-3">
        {Array.from({ length: 5 }, (_, i) => (
          <Card key={i} size="sm">
            <CardContent className="space-y-2">
              <Skeleton className="h-3 w-16" />
              <Skeleton className="h-6 w-20" />
            </CardContent>
          </Card>
        ))}
      </div>

      <div className="grid grid-cols-1 gap-6 @2xl:grid-cols-2">
        <Card>
          <CardContent className="space-y-3">
            <Skeleton className="h-4 w-32" />
            {Array.from({ length: 4 }, (_, i) => (
              <Skeleton key={i} className="h-10 w-full" />
            ))}
          </CardContent>
        </Card>
        <Card>
          <CardContent className="space-y-3">
            <Skeleton className="h-4 w-24" />
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-3 w-full" />
            ))}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardContent className="space-y-3">
          <Skeleton className="h-4 w-28" />
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3">
            {Array.from({ length: 6 }, (_, i) => (
              <div key={i} className="space-y-1">
                <Skeleton className="h-3 w-16" />
                <Skeleton className="h-4 w-24" />
              </div>
            ))}
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
