import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  DownloadGlassIcon,
  FolderInputGlassIcon,
  PlusGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { AddTrustedCaDialog } from '../../components/certificates/AddTrustedCaDialog'
import { AutoHostList } from '../../components/certificates/AutoHostList'
import { CertCalendarCard } from '../../components/certificates/CertCalendarCard'
import { CertBudgetCard } from '../../components/certificates/CertBudgetCard'
import { CertDetailSheet } from '../../components/certificates/CertDetailSheet'
import { CertHubList } from '../../components/certificates/CertHubList'
import { CertTimeline } from '../../components/certificates/CertTimeline'
import {
  domainHealth,
  isHealthFilter,
  type HealthFilter,
  type TimelineItem,
} from '../../components/certificates/certHealth'
import { certLifecycle } from '../../components/brand/certLifecycle'
import { RenewCertificateButton } from '../../components/RenewCertificateButton'
import { usePrefersReducedMotion } from '../../hooks/usePrefersReducedMotion'
import { useAbilities } from '../../hooks/useAbilities'
import { TRUST_BUNDLE_URL } from '../../queries/trustedCas'
import { CTWatchCard } from '../../components/certificates/CTWatchCard'
import { InternalCaCard } from '../../components/certificates/InternalCaCard'
import { OwnCertPanel } from '../../components/certificates/OwnCertPanel'
import { RenewHooksCard } from '../../components/certificates/RenewHooksCard'
import { ServedCheckCard } from '../../components/certificates/ServedCheck'
import { OwnCertUploadDialog } from '../../components/certificates/OwnCertUploadDialog'
import { TrustedCaPanel } from '../../components/certificates/TrustedCaPanel'
import { CliHints } from '../../components/cli/CliHints'

// The wizard parses certificates in the browser, so it loads only when opened.
const CertImportWizard = lazy(() =>
  import('../../components/certificates/CertImportWizard').then((m) => ({
    default: m.CertImportWizard,
  })),
)
import { CertificatesEmptyState } from '../../components/empty/CertificatesEmptyState'
import { EnableHttpsCard } from '../../components/EnableHttpsCard'
import { PageTemplate } from '../../components/shell/PageTemplate'
import { activeClient } from '../../lib/cliCommand'
import {
  mergeCertificateCenterRows,
  type CertificateCenterRow,
} from '../../lib/certificateCenter'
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
  health?: HealthFilter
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
    ...(isHealthFilter(search.health) ? { health: search.health } : {}),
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
  const reduced = usePrefersReducedMotion()
  const list = useRef<HTMLUListElement>(null)
  // On a phone the strip scrolls sideways, so centre the open tab once layout is done.
  useEffect(() => {
    const frame = requestAnimationFrame(() => {
      const ul = list.current
      const tab = ul?.querySelector<HTMLElement>('[data-hub-tab-active]')
      if (!ul || !tab) return
      const left = Math.max(
        0,
        tab.offsetLeft - (ul.clientWidth - tab.offsetWidth) / 2,
      )
      ul.scrollTo({ left, behavior: reduced ? 'auto' : 'smooth' })
    })
    return () => {
      cancelAnimationFrame(frame)
    }
  }, [view, reduced])
  return (
    <nav aria-label={t('certHub.tabsLabel')}>
      <ul ref={list} className="relative -mb-px flex gap-1 overflow-x-auto">
        {CERT_HUB_VIEWS.map((v) => (
          <li key={v} className="shrink-0">
            <Link
              to="/domains/certificates"
              search={{ view: v === 'domains' ? undefined : v }}
              // An empty search matches every view, so only the open tab may count as current.
              activeOptions={{ includeSearch: true, explicitUndefined: true }}
              aria-current={v === view ? 'page' : undefined}
              data-hub-tab-active={v === view ? '' : undefined}
              className={cn(
                'inline-flex h-9 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 text-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring',
                v === view
                  ? 'border-state-accent text-foreground'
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
  const navigate = Route.useNavigate()
  const { data: certificates } = useSuspenseQuery(certificatesQueryOptions())
  const [query, setQuery] = useState('')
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
      </div>
      {rows.length > 0 ? (
        <CertTimeline
          items={domainTimelineItems(rows)}
          active={search.health ?? null}
          onFilter={(h) => {
            setSearch({ health: h ?? undefined })
          }}
          onOpen={(domain) => {
            setSearch({ cert: domain })
          }}
          fix={(item) => {
            const row = rows.find((r) => r.domain === item.id)
            return row?.appName && (!row.cert || row.cert.source === 'acme') ? (
              <RenewCertificateButton
                appName={row.appName}
                domain={row.domain}
              />
            ) : null
          }}
        />
      ) : null}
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
          health={search.health === 'unused' ? null : (search.health ?? null)}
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
    </div>
  )
}

function domainTimelineItems(rows: CertificateCenterRow[]): TimelineItem[] {
  return rows.flatMap((r) => {
    const health = domainHealth(r)
    const notAfter = r.cert?.not_after
    if (!health || !notAfter) return []
    const { days } = certLifecycle(r.cert?.status ?? '', notAfter, 0)
    return [{ id: r.domain, name: r.domain, notAfter, days, health }]
  })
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
      <CertCalendarCard />
    </div>
  )
}

function CertificatesHub() {
  const { t } = useTranslation('https')
  const { t: tc } = useTranslation('trustedCas')
  const { t: ti } = useTranslation('certImport')
  const search = Route.useSearch()
  const view = search.view ?? 'domains'
  const navigate = Route.useNavigate()
  const [dialog, setDialog] = useState<'upload' | 'import' | 'addCa' | null>(
    null,
  )
  const canDownload = useAbilities().can('read:sensitive')
  const setHealth = (h: HealthFilter | null) => {
    void navigate({
      search: (prev) => ({ ...prev, health: h ?? undefined }),
      replace: true,
    })
  }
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
      helpPath="/domain-certificates"
      tabs={
        <div className="flex items-center gap-2">
          <div className="min-w-0 flex-1">
            <HubTabs view={view} counts={{ domains: risk.length }} />
          </div>
          {view === 'trust' && canDownload ? (
            <Button
              size="sm"
              variant="outline"
              render={<a href={TRUST_BUNDLE_URL} download="ca-bundle.pem" />}
              nativeButton={false}
            >
              <DownloadGlassIcon size="1.1em" aria-hidden="true" />
              <span className="hidden sm:inline">{tc('download')}</span>
            </Button>
          ) : null}
          {view === 'trust' ? (
            <Button
              size="sm"
              writeAction
              onClick={() => {
                setDialog('addCa')
              }}
            >
              <PlusGlassIcon size="1.1em" aria-hidden="true" />
              <span className="hidden sm:inline">{tc('add.open')}</span>
            </Button>
          ) : view === 'settings' ? null : (
            <Button
              size="sm"
              writeAction
              title={t('certHub.offlineHint')}
              onClick={() => {
                setDialog('upload')
              }}
            >
              <UploadGlassIcon size="1.1em" aria-hidden="true" />
              <span className="hidden sm:inline">{t('certHub.uploadOwn')}</span>
            </Button>
          )}
          {view === 'library' ? (
            <Button
              size="sm"
              variant="outline"
              writeAction
              aria-label={ti('open')}
              onClick={() => {
                setDialog('import')
              }}
            >
              <FolderInputGlassIcon size="1.1em" aria-hidden="true" />
              <span className="hidden sm:inline">{ti('open')}</span>
            </Button>
          ) : null}
          <CliHints
            title={t('certHub.cli.title')}
            info={t(`certHub.info.${view}`)}
            items={commands}
          />
        </div>
      }
    >
      {view === 'domains' ? <DomainsView search={search} /> : null}
      {view === 'library' ? (
        <OwnCertPanel
          health={search.health ?? null}
          onHealth={setHealth}
          onUpload={() => {
            setDialog('upload')
          }}
        />
      ) : null}
      {view === 'trust' ? (
        <div className="space-y-3">
          <TrustedCaPanel
            health={search.health === 'unused' ? null : (search.health ?? null)}
            onHealth={setHealth}
            onAdd={() => {
              setDialog('addCa')
            }}
          />
          <InternalCaCard />
        </div>
      ) : null}
      {view === 'settings' ? <SettingsView /> : null}
      <OwnCertUploadDialog
        open={dialog === 'upload'}
        target={null}
        onOpenChange={(open) => {
          setDialog(open ? 'upload' : null)
        }}
      />
      {dialog === 'import' ? (
        <Suspense fallback={null}>
          <CertImportWizard
            open
            onOpenChange={(open) => {
              setDialog(open ? 'import' : null)
            }}
          />
        </Suspense>
      ) : null}
      <AddTrustedCaDialog
        open={dialog === 'addCa'}
        onOpenChange={(open) => {
          setDialog(open ? 'addCa' : null)
        }}
      />
    </PageTemplate>
  )
}
