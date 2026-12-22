import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { DomainManagedByStackBanner } from '../../components/stacks/ManagedByStackNotice'
import {
  DomainServingPath,
  HostServingPath,
} from '../../components/domains/DomainServingPath'
import { StuckPanel } from '../../components/StuckPanel'
import { DomainPolicyPage } from '../../components/domain/DomainPolicyPage'
import { DOMAIN_TABS } from '../../components/domain/domainTabs'
import {
  DETAIL_TABS,
  validateDomainSearch,
} from '../../components/domain/domainSearch'
import { domainPoliciesQueryOptions } from '../../queries/domainPolicies'
import { domainDetailQueryOptions } from '../../queries/domainDetail'

// Without an app scope the hostname opens the aggregated detail page.
const DomainDetailPage = lazy(
  () => import('../../components/domainDetail/DomainDetailPage'),
)

export const Route = createFileRoute('/domains/$domain')({
  validateSearch: validateDomainSearch,
  loaderDeps: ({ search }) => ({ app: search.app }),
  loader: ({ context: { queryClient }, params, deps }) => {
    if (!deps.app) {
      void queryClient
        .prefetchQuery(domainDetailQueryOptions(params.domain))
        .catch(() => undefined)
      return undefined
    }
    return queryClient
      .ensureQueryData(domainPoliciesQueryOptions(deps.app, params.domain))
      .catch(() => undefined)
  },
  component: DomainRoute,
})

function DomainRoute() {
  const { domain } = Route.useParams()
  const { app, tab, fix } = Route.useSearch()
  const navigate = Route.useNavigate()
  const detailTab = DETAIL_TABS.find((x) => x === tab)
  const policyTab = DOMAIN_TABS.find((x) => x === tab)
  if (!app) {
    return (
      <div className="space-y-4">
        <HostServingPath hostname={domain} />
        <Suspense fallback={null}>
          <DomainDetailPage
            hostname={domain}
            tab={detailTab}
            onTab={(next) => {
              void navigate({ search: { app: '', tab: next }, replace: true })
            }}
          />
        </Suspense>
      </div>
    )
  }
  return (
    <div className="space-y-4">
      <DomainManagedByStackBanner domain={domain} />
      {app ? <StuckPanel kind="domain" name={domain} appName={app} /> : null}
      <DomainServingPath appName={app} />
      <DomainPolicyPage
        app={app}
        domain={domain}
        tab={policyTab ?? 'overview'}
        fix={fix}
        onTab={(next) => {
          void navigate({ search: { app, tab: next }, replace: true })
        }}
      />
    </div>
  )
}
