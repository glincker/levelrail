import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ChevronRightGlassIcon,
  DownloadGlassIcon,
  RotateCwGlassIcon,
  SearchGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { certLifecycle } from '../brand/certLifecycle'
import { isInternalCert, isProxyManagedCert } from '../../lib/certStatus'
import type { CertificateCenterRow } from '../../lib/certificateCenter'
import {
  certBadgesFor,
  certCsvRows,
  isAtRisk,
  matchesFilter,
  matchesQuery,
} from '../../lib/certHub'
import { CERT_HUB_FILTERS, type CertHubFilter } from '../../lib/certHubSearch'
import { CertHubBadges, IssuerLogo } from './CertHubBadges'
import { CertRotateDialog } from './CertRotateDialog'
import { CertDaysChip } from './CertDaysChip'
import { CertRowRenew } from './CertRowRenew'
import { sortCertRows } from '../../lib/certExpiry'
import { downloadCsv } from '../../lib/csvExport'
import {
  ROW_CLASS,
  domainHealth,
  useExpiryWarnDays,
  domainRowId,
  type CertHealth,
} from './certHealth'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { RetryStalledButton } from '../CertificateCenterTable'

function HubRow({
  row,
  selected,
  onOpen,
  picking,
  picked,
  onPick,
}: {
  row: CertificateCenterRow
  selected: boolean
  onOpen: (domain: string) => void
  picking: boolean
  picked: boolean
  onPick: (domain: string, on: boolean) => void
}) {
  const { t } = useTranslation('https')
  const { t: tRotate } = useTranslation('certRotate')
  const { t: ts } = useTranslation('settings')
  const { cert, appName, domain } = row
  const failure = cert?.acme_failure ?? row.acmeFailure
  const warnDays = useExpiryWarnDays()
  const internal = cert ? isInternalCert(cert) : false
  const proxy = cert ? isProxyManagedCert(cert) : row.tlsOwner === 'proxy'
  const life = certLifecycle(cert?.status ?? '', cert?.not_after, 0)
  const canRenew =
    Boolean(appName) && !proxy && (!cert || cert.source === 'acme')
  return (
    <li
      data-list-row
      id={domainRowId(domain)}
      tabIndex={-1}
      className={cn(ROW_CLASS, selected && 'bg-muted/60')}
    >
      {picking ? (
        <Checkbox
          checked={picked}
          aria-label={tRotate('pick', { domain })}
          onCheckedChange={(on) => {
            onPick(domain, on)
          }}
        />
      ) : null}
      <IssuerLogo issuer={cert?.issuer} kind={cert?.kind} />
      <button
        type="button"
        onClick={() => {
          onOpen(domain)
        }}
        aria-label={t('certHub.openDetail', { domain })}
        className="flex min-w-0 flex-1 basis-48 flex-col items-start rounded text-left outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <span className="w-full truncate font-mono text-sm font-medium text-foreground">
          <ClipReveal text={domain} />
          {domain}
        </span>
        <span className="w-full truncate text-xs text-muted-foreground">
          <ClipReveal
            text={`${appName ?? t('certHub.noApp')}${cert?.issuer ? ` · ${cert.issuer}` : ''}`}
          />
          {appName ?? t('certHub.noApp')}
          {cert?.issuer ? ` · ${cert.issuer}` : ''}
        </span>
      </button>
      <CertHubBadges badges={certBadgesFor(row)} max={3} />
      {cert && !internal && cert.not_after ? (
        <CertDaysChip days={life.days} warnDays={warnDays} />
      ) : (
        <span
          className={cn(
            'w-32 shrink-0 text-xs sm:w-34',
            row.acmeFailure ? 'text-tone-danger' : 'text-muted-foreground',
          )}
        >
          {row.acmeFailure
            ? ts('certificatesPage.table.notIssued')
            : t('certHub.autoRenewed')}
        </span>
      )}
      <span className="ml-auto flex shrink-0 items-center gap-1">
        {canRenew && appName && (isAtRisk(row) || failure) ? (
          <CertRowRenew
            appName={appName}
            domain={domain}
            notAfter={cert?.not_after}
            failure={failure}
          />
        ) : null}
        <span aria-hidden="true" className="p-1 text-muted-foreground">
          <ChevronRightGlassIcon size="1em" />
        </span>
      </span>
    </li>
  )
}

/** Filterable, searchable certificate list that scrolls inside itself, not the page. */
export function CertHubList({
  rows,
  health = null,
  filter,
  query,
  selected,
  onFilter,
  onQuery,
  onOpen,
}: {
  rows: CertificateCenterRow[]
  health?: CertHealth | null
  filter: CertHubFilter
  query: string
  selected?: string
  onFilter: (f: CertHubFilter) => void
  onQuery: (q: string) => void
  onOpen: (domain: string) => void
}) {
  const { t } = useTranslation('https')
  const { t: tRotate } = useTranslation('certRotate')
  const [picking, setPicking] = useState(false)
  const [picked, setPicked] = useState<string[]>([])
  const [rotating, setRotating] = useState<string[] | null>(null)
  const visible = sortCertRows(rows).filter(
    (r) =>
      matchesFilter(r, filter) &&
      matchesQuery(r, query) &&
      (health === null || domainHealth(r) === health),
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
                  'inline-flex h-7 max-sm:min-h-8 items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
                  filter === f
                    ? 'border-state-accent bg-state-selected text-foreground'
                    : 'border-border text-muted-foreground hover:text-foreground',
                  f === 'risk' &&
                    filter !== f &&
                    'border-tone-danger-border text-tone-danger',
                )}
              >
                <span
                  aria-hidden="true"
                  className={cn(
                    'size-1.5 rounded-full bg-state-accent',
                    filter !== f && 'opacity-0',
                  )}
                />
                {t(`certHub.filter.${f}`)}
                <span className="tabular-nums">{counts[f]}</span>
              </button>
            ),
          )}
        </div>
        <Button
          size="sm"
          variant={picking ? 'default' : 'outline'}
          aria-pressed={picking}
          onClick={() => {
            setPicking(!picking)
            setPicked([])
          }}
        >
          <RotateCwGlassIcon size="1.1em" aria-hidden="true" />
          {picking ? tRotate('cancelSelect') : tRotate('select')}
        </Button>
        {picking ? (
          <>
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                setPicked(visible.map((r) => r.domain))
              }}
            >
              {tRotate('selectShown', { count: visible.length })}
            </Button>
            <Button
              size="sm"
              writeAction
              disabled={picked.length === 0}
              onClick={() => {
                setRotating(picked)
              }}
            >
              {tRotate('rotateSelected', { count: picked.length })}
            </Button>
          </>
        ) : null}
        <Button
          size="sm"
          variant="outline"
          disabled={visible.length === 0}
          onClick={() => {
            downloadCsv(
              'certificates.csv',
              certCsvRows(
                ['domain', 'app', 'issuer', 'expires', 'status'].map((c) =>
                  t(`certHub.csv.${c}`),
                ),
                visible,
              ),
            )
          }}
        >
          <DownloadGlassIcon size="1.1em" aria-hidden="true" />
          {t('certHub.csv.export')}
        </Button>
        <RetryStalledButton rows={rows} />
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
          className="max-h-[calc(100dvh-26rem)] min-h-48 divide-y divide-border overflow-y-auto overscroll-contain rounded-lg border border-border bg-card"
        >
          {visible.map((row) => (
            <HubRow
              key={row.domain}
              row={row}
              selected={row.domain === selected}
              onOpen={onOpen}
              picking={picking}
              picked={picked.includes(row.domain)}
              onPick={(domain, on) => {
                setPicked(
                  on ? [...picked, domain] : picked.filter((d) => d !== domain),
                )
              }}
            />
          ))}
        </ul>
      )}
      <CertRotateDialog
        selection={rotating ? { domains: rotating } : null}
        onClose={() => {
          setRotating(null)
          setPicking(false)
          setPicked([])
        }}
      />
    </div>
  )
}

// ref: d3cc36d06bbf
