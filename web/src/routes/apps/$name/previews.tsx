import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '../../../i18n/untypedNamespaceT'
import { usePreviewTarget } from '../../../hooks/usePreviewTarget'
import { useApp } from '../../../queries/apps'
import { useGitSource } from '../../../queries/gitSources'
import { usePreviewEnvironments } from '../../../queries/previewEnvironments'
import { showPreviewExtras } from '../../../lib/appTabState'
import { isAzureDevOpsSource } from '../../../lib/gitProviderSupport'
import { PreviewEnvironmentsCard } from '../../../components/PreviewEnvironmentsCard'
import { PreviewTtlCard } from '../../../components/PreviewTtlCard'
import { BranchDeploysCard } from '../../../components/BranchDeploysCard'
import { DeployContextsCard } from '../../../components/DeployContextsCard'
import { ShippedCommentToggle } from '../../../components/ShippedCommentToggle'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'

// Policy and lifecycle forms sit below the fold, so they load on demand to keep the route chunk small.
const PreviewPolicyCard = lazy(() =>
  import('../../../components/PreviewPolicyCard').then((m) => ({
    default: m.PreviewPolicyCard,
  })),
)
const PreviewLifecycleCard = lazy(() =>
  import('../../../components/PreviewLifecycleCard').then((m) => ({
    default: m.PreviewLifecycleCard,
  })),
)

export const Route = createFileRoute('/apps/$name/previews')({
  component: PreviewsSection,
})

function PreviewsSection() {
  const { name } = Route.useParams()
  const { data: app } = useApp(name)
  const t = useUntypedNamespaceT('previews')
  // Previews of a compose or multi-service app belong to the whole app, not to this service.
  const { target, pending } = usePreviewTarget(name)
  const source = useGitSource(target)
  const isAzure = isAzureDevOpsSource(source.data)
  const previews = usePreviewEnvironments(target)
  const extras = showPreviewExtras({
    loading: source.isLoading || previews.isLoading,
    prPreviewsOn: source.data?.preview_enabled ?? false,
    previewCount: previews.data?.length ?? 0,
  })

  if (pending) return <LevelrailLoader />

  return (
    <div className="space-y-6">
      <PreviewEnvironmentsCard
        app={target === name ? app : { ...app, name: target }}
      />
      {isAzure ? (
        <p className="text-sm text-muted-foreground">{t('azureHint')}</p>
      ) : null}
      {extras ? <PreviewTtlCard /> : null}
      <BranchDeploysCard appName={target} grouped={target !== name} />
      <ShippedCommentToggle appName={target} />
      {extras ? <DeployContextsCard appName={target} /> : null}
      {extras ? (
        <Suspense fallback={null}>
          <PreviewPolicyCard appName={target} />
          <PreviewLifecycleCard appName={target} />
        </Suspense>
      ) : null}
    </div>
  )
}
