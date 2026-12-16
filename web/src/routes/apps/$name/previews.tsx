import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '../../../i18n/untypedNamespaceT'
import { useApp } from '../../../queries/apps'
import { useGitSource } from '../../../queries/gitSources'
import { usePreviewEnvironments } from '../../../queries/previewEnvironments'
import { showPreviewExtras } from '../../../lib/appTabState'
import { supportsPrFeatures } from '../../../lib/gitProviderSupport'
import { PreviewEnvironmentsCard } from '../../../components/PreviewEnvironmentsCard'
import { PreviewTtlCard } from '../../../components/PreviewTtlCard'
import { BranchDeploysCard } from '../../../components/BranchDeploysCard'
import { DeployContextsCard } from '../../../components/DeployContextsCard'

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
  const source = useGitSource(name)
  const prPreviews = supportsPrFeatures(source.data?.connection?.provider)
  const previews = usePreviewEnvironments(name)
  const extras = showPreviewExtras({
    loading: source.isLoading || previews.isLoading,
    prPreviewsOn: source.data?.preview_enabled ?? false,
    previewCount: previews.data?.length ?? 0,
  })

  return (
    <div className="space-y-6">
      {prPreviews ? (
        <PreviewEnvironmentsCard app={app} />
      ) : (
        <p className="text-sm text-muted-foreground" role="status">
          {t('pushOnlyProvider')}
        </p>
      )}
      {extras ? <PreviewTtlCard /> : null}
      <BranchDeploysCard appName={name} />
      {extras ? <DeployContextsCard appName={name} /> : null}
      {extras && prPreviews ? (
        <Suspense fallback={null}>
          <PreviewPolicyCard appName={name} />
          <PreviewLifecycleCard appName={name} />
        </Suspense>
      ) : null}
    </div>
  )
}
