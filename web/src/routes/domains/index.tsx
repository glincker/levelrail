import { createFileRoute, redirect } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { lazy, Suspense, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { usePageTitle } from '../../hooks/usePageTitle'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { appListQueryOptions } from '../../queries/apps'
import { certificatesQueryOptions } from '../../queries/certificates'
import {
  domainsQueryOptions,
  ingressSettingsQueryOptions,
} from '../../queries/domains'
import { dashboardUrlQueryOptions } from '../../queries/dashboardUrl'
import { ListKeyboardHint } from '../../components/ListKeyboardHint'
import { useListKeyboard } from '../../hooks/useListKeyboard'
import { DomainsTable } from '../../components/DomainsTable'
import { ParkedDomainsGroup } from '../../components/domains/ParkedDomainsGroup'
import { DomainsFirstRun } from '../../components/domains/DomainsFirstRun'
import {
  DomainsHeading,
  DomainsHero,
} from '../../components/domains/DomainsHero'
import { DomainsNextAction } from '../../components/domains/DomainsNextAction'
import {
  expiryMarks,
  hostOf,
  isExpiring,
  isOwnDomain,
  isStatusFilter,
  needsAttention,
  type StatusFilter,
} from '../../components/domains/domainStats'
import { usePlatformStatus } from '../../components/platform/usePlatformStatus'
import { DashboardDomainCard } from '../../components/domains/DashboardDomainCard'
import { DashboardTunnelCard } from '../../components/domains/DashboardTunnelCard'
import { RouterPortsCard } from '../../components/domains/RouterPortsCard'
import { AccessPanel } from '../../components/domains/AccessPanel'
import { AccessSuggestionBanner } from '../../components/domains/AccessSuggestionBanner'
import { accessSetupQueryOptions } from '../../queries/accessSetup'
import { FixDomainsButton } from '../../components/domains/FixDomainsDialog'
import { CheckAllDomainsButton } from '../../components/domains/CheckAllDomains'
import { DomainAttachButton } from '../../components/domainAttach/DomainAttachActions'
import { DomainMoveButton } from '../../components/domainMoveAll/DomainMoveButton'
import { TrafficProblemsBanner } from '../../components/domains/TrafficProblemsBanner'
import { serverAddressQueryOptions } from '../../queries/serverAddress'
import { useProxyIntegration } from '../../queries/proxyIntegration'
import { proxyCertStatus } from '../../lib/certStatus'
import { DASHBOARD_URL_ANCHOR } from '../../queries/dashboardUrl'
import { HelpLink } from '../../components/HelpLink'

const AddDomainsDialog = lazy(() =>
  import('../../components/AddDomainsDialog').then((m) => ({
    default: m.AddDomainsDialog,
  })),
)
const SavedViewsMenu = lazy(() => import('../../components/SavedViewsMenu'))
import { CopyListView } from '../../components/CopyListView'
import { DomainTools } from '../../components/domainMove/DomainTools'
import { RedirectsCsvTools } from '../../components/domains/RedirectsCsvTools'
import { PageTemplate } from '../../components/shell/PageTemplate'
import { LazySourceFilterBar } from '../../components/cloudflareSource/lazy'
import {
  usePendingRefetch,
  useSourceFilter,
} from '../../hooks/useCloudflareSource'
import {
  cloudflareMetaOf,
  isSourceFilter,
  type SourceFilter,
} from '../../lib/cloudflareSource'

// The loader primes every query the page uses, so nothing fetches in a
// component body. Old /domains#dashboard-url links land on the new page.
export const Route = createFileRoute('/domains/')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { q?: string; source?: SourceFilter; add?: 1; filter?: StatusFilter } => ({
    ...(isStatusFilter(search.filter) && search.filter !== 'all'
      ? { filter: search.filter }
      : {}),
    ...(search.add === 1 || search.add === '1' ? { add: 1 as const } : {}),
    ...(typeof search.q === 'string' && search.q !== '' ? { q: search.q } : {}),
    ...(isSourceFilter(search.source) ? { source: search.source } : {}),
  }),
  beforeLoad: ({ location }) => {
    if (location.hash === DASHBOARD_URL_ANCHOR) {
      redirect({
        to: '/settings/platform/addresses',
        hash: DASHBOARD_URL_ANCHOR,
        replace: true,
        throw: true,
      })
    }
  },
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(domainsQueryOptions()),
      queryClient.ensureQueryData(certificatesQueryOptions()),
      queryClient.ensureQueryData(ingressSettingsQueryOptions()),
      queryClient.ensureQueryData(appListQueryOptions()),
      queryClient.ensureQueryData(dashboardUrlQueryOptions()),
      queryClient.prefetchQuery(serverAddressQueryOptions()),
      queryClient.prefetchQuery(accessSetupQueryOptions()),
    ]),
  component: DomainsPage,
})

function DomainsPage() {
  const { t } = useTranslation('domains')
  usePageTitle(t('page.title'))
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const { connected, source, setSource } = useSourceFilter(
    search.source,
    (next) => {
      void navigate({
        search: (prev) => ({
          ...prev,
          source: next === 'all' ? undefined : next,
        }),
        replace: true,
      })
    },
  )
  const { data: domains, refetch } = useSuspenseQuery(
    domainsQueryOptions(source),
  )
  const pending = usePendingRefetch(cloudflareMetaOf(domains), refetch)
  const { data: certificates } = useSuspenseQuery(certificatesQueryOptions())
  const { data: apps } = useSuspenseQuery(appListQueryOptions())
  const linkedAdd = search.add === 1
  const [addOpen, setAddOpen] = useState(linkedAdd && domains.length > 0)
  // Stays mounted once opened so the close animation runs.
  const [addSeen, setAddSeen] = useState(false)
  if (addOpen && !addSeen) setAddSeen(true)
  const {
    setContainer: setListContainer,
    hintOpen,
    closeHint,
  } = useListKeyboard<HTMLDivElement>()
  const query = search.q ?? ''
  const setQuery = (next: string) => {
    void navigate({
      search: (prev) => ({ ...prev, q: next || undefined }),
      replace: true,
    })
  }

  const status = search.filter ?? 'all'
  const setStatus = (next: StatusFilter) => {
    void navigate({
      search: (prev) => ({
        ...prev,
        filter: next === 'all' ? undefined : next,
      }),
      replace: true,
    })
  }
  const [dashboardOpen, setDashboardOpen] = useState(false)
  const { data: ingress } = useSuspenseQuery(ingressSettingsQueryOptions())
  const { data: dashboard } = useSuspenseQuery(dashboardUrlQueryOptions())

  const { data: proxy } = useProxyIntegration()
  const certByDomain = useMemo(() => {
    const byDomain = new Map(certificates.map((cert) => [cert.domain, cert]))
    for (const d of proxy?.domains ?? []) {
      const seen = d.certificate
        ? proxyCertStatus(d.domain, d.certificate)
        : undefined
      if (seen) byDomain.set(d.domain, seen)
    }
    return byDomain
  }, [certificates, proxy])
  const claimedBy = useMemo(
    () =>
      new Map(
        domains.map((d) => [
          d.domain,
          d.kind === 'standalone' ? (d.target ?? d.domain) : d.service_name,
        ]),
      ),
    [domains],
  )
  const appChoices = useMemo(
    () => apps.map((app) => ({ name: app.name })),
    [apps],
  )

  const { httpsOff } = usePlatformStatus()
  const noDomains = domains.length === 0
  const [attachOpen, setAttachOpen] = useState(linkedAdd && noDomains)
  // With no domain yet, every link opens the banner's dialog.
  const openAdd = () => {
    if (noDomains) setAttachOpen(true)
    else setAddOpen(true)
  }
  // The palette can add ?add=1 while this page is already open.
  const [seenLinked, setSeenLinked] = useState(linkedAdd)
  if (linkedAdd !== seenLinked) {
    setSeenLinked(linkedAdd)
    if (linkedAdd) openAdd()
  }
  const attention = domains.filter((d) =>
    needsAttention(d, certByDomain.get(d.domain)),
  ).length
  const expiring = domains.filter((d) =>
    isExpiring(d, certByDomain.get(d.domain)),
  ).length
  const dashboardSet =
    isOwnDomain(hostOf(dashboard.dashboard_url ?? '')) ||
    isOwnDomain(ingress.primary_domain)

  const help = (
    <HelpLink path="/domains-and-ingress" label={t('page.helpLabel')} />
  )
  const railCards = (
    <>
      <DashboardDomainCard
        open={dashboardOpen}
        onOpenChange={setDashboardOpen}
      />
      <DashboardTunnelCard />
      <RouterPortsCard />
      <AccessPanel onAdd={openAdd} />
    </>
  )
  return (
    <PageTemplate
      title={t('page.title')}
      className="gap-4 [--glinr-card-pad:--spacing(4)]"
      banner={
        noDomains ? (
          <DomainsFirstRun
            appCount={apps.length}
            domainCount={domains.length}
            httpsOff={httpsOff}
            onAdd={openAdd}
            heading={<DomainsHeading>{help}</DomainsHeading>}
            domainAction={
              <DomainAttachButton
                variant="default"
                open={attachOpen}
                onOpenChange={setAttachOpen}
              />
            }
          />
        ) : (
          <DomainsHero
            total={domains.length}
            attention={attention}
            expiring={expiring}
            httpsOff={httpsOff}
            certificates={expiryMarks(domains, certByDomain)}
            help={help}
            actions={
              <>
                <FixDomainsButton domains={domains} />
                <DomainMoveButton />
                <CheckAllDomainsButton domains={domains} />
                <Button
                  type="button"
                  size="sm"
                  onClick={() => {
                    setAddOpen(true)
                  }}
                >
                  <PlusGlassIcon size="1.4em" />
                  {t('page.add')}
                </Button>
              </>
            }
          />
        )
      }
    >
      <LazySourceFilterBar
        connected={connected}
        source={source}
        onChange={setSource}
        pending={pending}
        stale={cloudflareMetaOf(domains)?.stale === true}
      />
      {noDomains ? (
        <>
          <AccessSuggestionBanner />
          <div className="grid grid-cols-1 items-start gap-4 @min-[52rem]/page:grid-cols-3">
            {railCards}
          </div>
          <ParkedDomainsGroup />
        </>
      ) : (
        <div className="grid grid-cols-1 items-start gap-4 @min-[68rem]/page:grid-cols-[minmax(0,1fr)_18rem]">
          <div className="flex min-w-0 flex-col gap-4">
            <DomainsNextAction
              attention={status === 'attention' ? 0 : attention}
              httpsOff={httpsOff}
              dashboardSet={dashboardSet}
              onShowAttention={() => {
                setStatus('attention')
              }}
              onSetDashboard={() => {
                setDashboardOpen(true)
              }}
            />
            <AccessSuggestionBanner />
            <TrafficProblemsBanner
              onShowNotResolving={() => {
                setStatus('notResolving')
              }}
            />
            <ListKeyboardHint open={hintOpen} onClose={closeHint} />
            <div ref={setListContainer} className="contents">
              <DomainsTable
                domains={domains}
                certByDomain={certByDomain}
                appCount={apps.length}
                query={query}
                onQueryChange={setQuery}
                status={status}
                onStatusChange={setStatus}
                toolbar={
                  <>
                    <CopyListView
                      resource="domains"
                      partial={query !== '' || status !== 'all'}
                    />
                    <DomainTools domains={domains} apps={appChoices} />
                    <RedirectsCsvTools />
                    <Suspense fallback={null}>
                      <SavedViewsMenu
                        list="domains"
                        current={{
                          q: query,
                          status: status === 'all' ? '' : status,
                        }}
                        onApply={(f) => {
                          // One navigate, two in a row would race on the same URL.
                          void navigate({
                            search: (prev) => ({
                              ...prev,
                              q: f.q || undefined,
                              filter:
                                isStatusFilter(f.status) && f.status !== 'all'
                                  ? f.status
                                  : undefined,
                            }),
                            replace: true,
                          })
                        }}
                      />
                    </Suspense>
                  </>
                }
                onAdd={() => {
                  setAddOpen(true)
                }}
              />
            </div>
            <ParkedDomainsGroup />
          </div>
          <aside
            aria-label={t('page.railLabel')}
            className="grid min-w-0 grid-cols-1 items-start gap-4 @min-[48rem]/page:grid-cols-3 @min-[68rem]/page:grid-cols-1"
          >
            {railCards}
          </aside>
        </div>
      )}

      {addSeen ? (
        <Suspense fallback={null}>
          <AddDomainsDialog
            open={addOpen}
            onOpenChange={setAddOpen}
            apps={appChoices}
            claimedBy={claimedBy}
          />
        </Suspense>
      ) : null}
    </PageTemplate>
  )
}
