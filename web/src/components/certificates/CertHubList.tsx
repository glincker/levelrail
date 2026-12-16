import { useTranslation } from 'react-i18next'
import { ChevronRightGlassIcon, SearchGlassIcon } from '@thesvg/ui-react'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { ValidityBar } from '../brand/CertBadges'
import { certLifecycle } from '../brand/certLifecycle'
import { RenewCertificateButton } from '../RenewCertificateButton'
import {
  certExpiryDate,
  isInternalCert,
  isProxyManagedCert,
} from '../../lib/certStatus'
import type { CertificateCenterRow } from '../../lib/certificateCenter'
import {
  CERT_HUB_FILTERS,
  certBadgesFor,
  isAtRisk,
  matchesFilter,
  matchesQuery,
  type CertHubFilter,
} from '../../lib/certHub'
import { CertHubBadges, IssuerLogo } from './CertHubBadges'

function HubRow({
  row,
  selected,
  onOpen,
}: {
  row: CertificateCenterRow
  selected: boolean
  onOpen: (domain: string) => void
}) {
  const { t } = useTranslation('https')
  const { cert, appName, domain } = row
  const internal = cert ? isInternalCert(cert) : false
  const proxy = cert ? isProxyManagedCert(cert) : row.tlsOwner === 'proxy'
  const canRenew =
    Boolean(appName) && !proxy && (!cert || cert.source === 'acme')
  return (
    <li
      data-list-row
      className={cn(
        'flex flex-wrap items-center gap-x-3 gap-y-1.5 px-3 py-2 hover:bg-muted/40',
        selected && 'bg-muted/60',
      )}
    >
      <IssuerLogo issuer={cert?.issuer} kind={cert?.kind} />
      <button
        type="button"
        onClick={() => {
          onOpen(domain)
        }}
        aria-label={t('certHub.openDetail', { domain })}
        className="flex min-w-0 flex-1 basis-48 flex-col items-start rounded text-left outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <span
          className="w-full truncate font-mono text-sm font-medium text-foreground"
          title={domain}
        >
          {domain}
        </span>
        <span className="w-full truncate text-xs text-muted-foreground">
          {appName ?? t('certHub.noApp')}
          {cert?.issuer ? ` · ${cert.issuer}` : ''}
        </span>
      </button>
      <CertHubBadges badges={certBadgesFor(row)} max={3} />
      {cert && !internal && cert.not_after ? (
        <ValidityBar
          notBefore={cert.not_before}
          notAfter={cert.not_after}
          state={certLifecycle(cert.status, cert.not_after, 0).state}
          className="hidden md:flex"
        />
      ) : null}
      <span
        className="w-24 text-right text-xs tabular-nums text-muted-foreground"
        title={cert?.not_after}
      >
        {cert && !internal && cert.not_after
          ? certExpiryDate(cert.not_after)
          : t('certHub.autoRenewed')}
      </span>
      <span className="flex items-center gap-1">
        {canRenew && appName && isAtRisk(row) ? (
          <RenewCertificateButton appName={appName} domain={domain} />
        ) : null}
        <button
          type="button"
          tabIndex={-1}
          aria-hidden="true"
          onClick={() => {
            onOpen(domain)
          }}
          className="rounded p-1 text-muted-foreground hover:text-foreground"
        >
          <ChevronRightGlassIcon size="1em" />
        </button>
      </span>
    </li>
  )
}

/** Filterable, searchable certificate list that scrolls inside itself, not the page. */
export function CertHubList({
  rows,
  filter,
  query,
  selected,
  onFilter,
  onQuery,
  onOpen,
}: {
  rows: CertificateCenterRow[]
  filter: CertHubFilter
  query: string
  selected?: string
  onFilter: (f: CertHubFilter) => void
  onQuery: (q: string) => void
  onOpen: (domain: string) => void
}) {
  const { t } = useTranslation('https')
  const visible = rows.filter(
    (r) => matchesFilter(r, filter) && matchesQuery(r, query),
  )
  const counts = Object.fromEntries(
    CERT_HUB_FILTERS.map((f) => [
      f,
      rows.filter((r) => matchesFilter(r, f)).length,
    ]),
  ) as Record<CertHubFilter, number>

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <div
          role="group"
          aria-label={t('certHub.filterLabel')}
          className="flex flex-wrap gap-1"
        >
          {CERT_HUB_FILTERS.filter((f) => f === 'all' || counts[f] > 0).map(
            (f) => (
              <button
                key={f}
                type="button"
                aria-pressed={filter === f}
                onClick={() => {
                  onFilter(f)
                }}
                className={cn(
                  'inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
                  filter === f
                    ? 'border-foreground bg-foreground text-background'
                    : 'border-border text-muted-foreground hover:text-foreground',
                  f === 'risk' &&
                    filter !== f &&
                    'border-tone-danger-border text-tone-danger',
                )}
              >
                {t(`certHub.filter.${f}`)}
                <span className="tabular-nums">{counts[f]}</span>
              </button>
            ),
          )}
        </div>
        <label className="relative ml-auto w-full sm:w-56">
          <span className="sr-only">{t('certHub.search')}</span>
          <SearchGlassIcon
            size="0.9em"
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            type="search"
            value={query}
            placeholder={t('certHub.searchPlaceholder')}
            onChange={(e) => {
              onQuery(e.target.value)
            }}
            className="h-8 pl-8 text-sm"
          />
        </label>
      </div>
      {visible.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-sm text-muted-foreground">
          {t('certHub.noMatch')}
        </p>
      ) : (
        <ul
          aria-label={t('certHub.listLabel')}
          className="relative max-h-[calc(100dvh-22rem)] min-h-48 divide-y divide-border overflow-y-auto overscroll-contain rounded-lg border border-border bg-card"
        >
          {visible.map((row) => (
            <HubRow
              key={row.domain}
              row={row}
              selected={row.domain === selected}
              onOpen={onOpen}
            />
          ))}
        </ul>
      )}
    </div>
  )
}

// ref: d3cc36d06bbf
