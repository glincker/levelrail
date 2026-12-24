import { createFileRoute, Link, redirect } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { Fragment, lazy, Suspense, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { usePageTitle } from '../../hooks/usePageTitle'
import { GlobeGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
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
import { DomainsEmptyState } from '../../components/empty/DomainsEmptyState'
import { usePlatformStatus } from '../../components/platform/usePlatformStatus'
import { DashboardDomainCard } from '../../components/domains/DashboardDomainCard'
import { DashboardTunnelCard } from '../../components/domains/DashboardTunnelCard'
import { AccessPanel } from '../../components/domains/AccessPanel'
import { AccessSuggestionBanner } from '../../components/domains/AccessSuggestionBanner'
import { accessSetupQueryOptions } from '../../queries/accessSetup'
import { FixDomainsButton } from '../../components/domains/FixDomainsDialog'
import { DomainAttachButton } from '../../components/domainAttach/DomainAttachActions'
import { serverAddressQueryOptions } from '../../queries/serverAddress'
import { useProxyIntegration } from '../../queries/proxyIntegration'
import { proxyCertStatus } from '../../lib/certStatus'
import { DASHBOARD_URL_ANCHOR } from '../../queries/dashboardUrl'
import { HelpLink } from '../../components/HelpLink'
import { PageBanner } from '../../components/PageBanner'
import { LazyDomainsDiagram } from '../../components/banners/LazyDiagrams'

const AddDomainsDialog = lazy(() =>
  import('../../components/AddDomainsDialog').then((m) => ({
    default: m.AddDomainsDialog,
  })),
)
const SavedViewsMenu = lazy(() => import('../../components/SavedViewsMenu'))
import { CopyListView } from '../../components/CopyListView'
import { DomainTools } from '../../components/domainMove/DomainTools'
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
  ): { q?: string; source?: SourceFilter; add?: 1 } => ({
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
  // With domains, the table comes first and setup guidance follows it.
  const access = (
    <Fragment key="access">
      <AccessSuggestionBanner />
      <AccessPanel onAdd={openAdd} hideAdd={noDomains} />
    </Fragment>
  )
  const table = (
    <Fragment key="table">
      <ListKeyboardHint open={hintOpen} onClose={closeHint} />
      <div ref={setListContainer} className="contents">
        <DomainsTable
          domains={domains}
          certByDomain={certByDomain}
          appCount={apps.length}
          query={query}
          onQueryChange={setQuery}
          toolbar={
            <>
              <CopyListView resource="domains" partial={query !== ''} />
              <DomainTools domains={domains} apps={appChoices} />
              <Suspense fallback={null}>
                <SavedViewsMenu
                  list="domains"
                  current={{ q: query }}
                  onApply={(f) => {
                    setQuery(f.q ?? '')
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
    </Fragment>
  )
  const emptyStates = (
    <Fragment key="empty">
      {noDomains && apps.length > 0 ? (
        <DomainsEmptyState total={domains.length} onAdd={openAdd} />
      ) : null}

      {noDomains && apps.length === 0 ? (
        <DomainsFirstRun
          appCount={apps.length}
          domainCount={domains.length}
          httpsOff={httpsOff}
          onAdd={openAdd}
        />
      ) : null}
    </Fragment>
  )
  return (
    <PageTemplate
      title={t('page.title')}
      description={t('page.description')}
      helpPath={noDomains ? undefined : '/domains-and-ingress'}
      helpLabel={noDomains ? undefined : t('page.helpLabel')}
      actions={
        noDomains ? undefined : (
          <>
            <FixDomainsButton domains={domains} />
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
        )
      }
      banner={
        noDomains ? (
          <PageBanner
            icon={<GlobeGlassIcon size="1.4em" />}
            titleKey="domains:page.title"
            descriptionKey="domains:banner.description"
            action={
              <>
                {apps.length === 0 ? (
                  <Button
                    size="sm"
                    variant="outline"
                    render={<Link to="/apps/new" />}
                    nativeButton={false}
                  >
                    {t('banner.noAppsAction')}
                  </Button>
                ) : null}
                <DomainAttachButton
                  variant="default"
                  open={attachOpen}
                  onOpenChange={setAttachOpen}
                />
                <HelpLink
                  path="/domains-and-ingress"
                  label={t('page.helpLabel')}
                  labelOnMobile
                />
              </>
            }
            illustration={<LazyDomainsDiagram size="hero" />}
            size="hero"
          />
        ) : undefined
      }
    >
      <LazySourceFilterBar
        connected={connected}
        source={source}
        onChange={setSource}
        pending={pending}
        stale={cloudflareMetaOf(domains)?.stale === true}
      />
      <DashboardDomainCard />
      <DashboardTunnelCard />
      {noDomains ? [access, emptyStates] : [table, access]}

      <ParkedDomainsGroup />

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
