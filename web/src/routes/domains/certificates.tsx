import { useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { UploadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { AutoHostList } from '../../components/certificates/AutoHostList'
import { CertBudgetCard } from '../../components/certificates/CertBudgetCard'
import { CertDetailSheet } from '../../components/certificates/CertDetailSheet'
import { CertHubList } from '../../components/certificates/CertHubList'
import { CTWatchCard } from '../../components/certificates/CTWatchCard'
import { InternalCaCard } from '../../components/certificates/InternalCaCard'
import { OwnCertPanel } from '../../components/certificates/OwnCertPanel'
import { RenewHooksCard } from '../../components/certificates/RenewHooksCard'
import { ServedCheckCard } from '../../components/certificates/ServedCheck'
import { OwnCertUploadDialog } from '../../components/certificates/OwnCertUploadDialog'
import { TrustedCaPanel } from '../../components/certificates/TrustedCaPanel'
import { CliHints } from '../../components/cli/CliHints'
import { CertificatesEmptyState } from '../../components/empty/CertificatesEmptyState'
import { EnableHttpsCard } from '../../components/EnableHttpsCard'
import { PageTemplate } from '../../components/shell/PageTemplate'
import { activeClient } from '../../lib/cliCommand'
import { mergeCertificateCenterRows } from '../../lib/certificateCenter'
import {
  CERT_HUB_VIEWS,
  certHubCommands,
  isAtRisk,
  isCertHubFilter,
  isCertHubView,
  type CertHubFilter,
  type CertHubView,
} from '../../lib/certHub'
import { certificatesQueryOptions } from '../../queries/certificates'
import { domainsQueryOptions } from '../../queries/domains'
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

interface HubSearch {
  source?: SourceFilter
  view?: CertHubView
  filter?: CertHubFilter
  cert?: string
}

// One certificates home: every view is a search param on this route, so the
// shell's Domains strip and the hub tabs never change under the user.
export const Route = createFileRoute('/domains/certificates')({
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(certificatesQueryOptions()),
      queryClient.ensureQueryData(domainsQueryOptions()),
    ]),
  validateSearch: (search: Record<string, unknown>): HubSearch => ({
    ...(isSourceFilter(search.source) ? { source: search.source } : {}),
    ...(isCertHubView(search.view) && search.view !== 'domains'
      ? { view: search.view }
      : {}),
    ...(isCertHubFilter(search.filter) && search.filter !== 'all'
      ? { filter: search.filter }
      : {}),
    ...(typeof search.cert === 'string' && search.cert !== ''
      ? { cert: search.cert }
      : {}),
  }),
  component: CertificatesHub,
})

function HubTabs({
  view,
  counts,
}: {
  view: CertHubView
  counts: Partial<Record<CertHubView, number>>
}) {
  const { t } = useTranslation('https')
  return (
    <nav aria-label={t('certHub.tabsLabel')}>
      <ul className="-mb-px flex gap-1 overflow-x-auto">
        {CERT_HUB_VIEWS.map((v) => (
          <li key={v} className="shrink-0">
            <Link
              to="/domains/certificates"
              search={v === 'domains' ? {} : { view: v }}
              aria-current={v === view ? 'page' : undefined}
              className={cn(
                'inline-flex h-9 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 text-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring',
                v === view
                  ? 'border-primary text-foreground'
                  : 'border-transparent text-muted-foreground hover:text-foreground',
              )}
            >
              {t(`certHub.tab.${v}`)}
              {counts[v] ? (
                <span className="rounded-full bg-tone-danger-soft px-1.5 text-xs tabular-nums text-tone-danger">
                  {counts[v]}
                </span>
              ) : null}
            </Link>
          </li>
        ))}
      </ul>
    </nav>
  )
}

function DomainsView({ search }: { search: HubSearch }) {
  const { t } = useTranslation('https')
  const navigate = Route.useNavigate()
  const { data: certificates } = useSuspenseQuery(certificatesQueryOptions())
  const [query, setQuery] = useState('')
  const [uploadOpen, setUploadOpen] = useState(false)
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
  const rows = mergeCertificateCenterRows(domains, certificates)
  const selected = rows.find((r) => r.domain === search.cert)
  const setSearch = (patch: Partial<HubSearch>) => {
    void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: true })
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <LazySourceFilterBar
          connected={connected}
          source={source}
          onChange={setSource}
          pending={pending}
          stale={cloudflareMetaOf(domains)?.stale === true}
        />
        <Button
          size="sm"
          writeAction
          className="ml-auto"
          onClick={() => {
            setUploadOpen(true)
          }}
        >
          <UploadGlassIcon size="1.2em" aria-hidden="true" />
          {t('certHub.uploadOwn')}
        </Button>
      </div>
      {rows.length > 0 ? (
        <ServedCheckCard
          onOpenHost={(domain) => {
            setSearch({ cert: domain })
          }}
        />
      ) : null}
      {rows.length === 0 ? (
        <CertificatesEmptyState total={0} />
      ) : (
        <CertHubList
          rows={rows}
          filter={search.filter ?? 'all'}
          query={query}
          selected={search.cert}
          onFilter={(f) => {
            setSearch({ filter: f === 'all' ? undefined : f })
          }}
          onQuery={setQuery}
          onOpen={(domain) => {
            setSearch({ cert: domain })
          }}
        />
      )}
      <CertDetailSheet
        row={selected}
        onClose={() => {
          setSearch({ cert: undefined })
        }}
      />
      <OwnCertUploadDialog
        open={uploadOpen}
        target={null}
        onOpenChange={setUploadOpen}
      />
    </div>
  )
}

function SettingsView() {
  const { data: certificates } = useSuspenseQuery(certificatesQueryOptions())
  const hosts = certificates.map((c) => c.domain)
  return (
    <div className="grid gap-3 lg:grid-cols-2">
      <EnableHttpsCard compact />
      <CertBudgetCard />
      <CTWatchCard />
      <AutoHostList />
      <RenewHooksCard hosts={hosts} />
    </div>
  )
}

function CertificatesHub() {
  const { t } = useTranslation('https')
  const search = Route.useSearch()
  const view = search.view ?? 'domains'
  const { data: certificates } = useSuspenseQuery(certificatesQueryOptions())
  const { data: domains } = useSuspenseQuery(domainsQueryOptions())
  const rows = mergeCertificateCenterRows(domains, certificates)
  const risk = rows.filter(isAtRisk)
  // Renew only applies to ACME certificates, not uploaded or library ones.
  const focus = risk.find(
    (r) => r.appName && (!r.cert || r.cert.source === 'acme'),
  )
  const commands = certHubCommands(
    activeClient(),
    view,
    focus?.appName ? { app: focus.appName, domain: focus.domain } : undefined,
  ).map((c) => ({ ...c, label: t(`certHub.cli.${c.id}`) }))

  return (
    <PageTemplate
      title={t('certHub.title')}
      description={t('certHub.description')}
      helpPath="/domain-certificates"
      tabs={<HubTabs view={view} counts={{ domains: risk.length }} />}
      aside={
        <CliHints
          title={t('certHub.cli.title')}
          info={t(`certHub.info.${view}`)}
          items={commands}
        />
      }
      asideLabel={t('certHub.cli.title')}
    >
      {view === 'domains' ? <DomainsView search={search} /> : null}
      {view === 'library' ? <OwnCertPanel /> : null}
      {view === 'trust' ? (
        <div className="space-y-3">
          <InternalCaCard />
          <TrustedCaPanel />
        </div>
      ) : null}
      {view === 'settings' ? <SettingsView /> : null}
    </PageTemplate>
  )
}
