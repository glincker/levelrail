import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { LazyCloudflareBadge } from './cloudflareSource/lazy'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { ListKeyboardHint } from '@/components/ListKeyboardHint'
import { useListKeyboard } from '../hooks/useListKeyboard'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../lib/apiError'
import {
  certExpiryDate,
  certRenewalBadge,
  certStatusMeta,
  isInternalCert,
  isProxyManagedCert,
} from '../lib/certStatus'
import {
  certificatesKeys,
  type CertificateStatus,
} from '../queries/certificates'
import { renewDomainCertificate } from '../queries/domainTlsCert'
import type { CertificateCenterRow } from '../lib/certificateCenter'
import { BrandBadge } from './brand/BrandBadge'
import { ValidityBar } from './brand/CertBadges'
import { certLifecycle } from './brand/certLifecycle'
import { DomainTLSCertControl } from './DomainTLSCertControl'
import { EmptyNextAction } from './EmptyNextAction'
import { RenewCertificateButton } from './RenewCertificateButton'
import { formatDateTime } from '@/lib/formatDate'

const ocspVariant = {
  good: 'success',
  revoked: 'destructive',
  stale: 'warning',
  unknown: 'muted',
  no_staple: 'muted',
} as const

// OcspBadge stays hidden for no_responder, the neutral case for CAs without OCSP.
function OcspBadge({ cert }: { cert: CertificateStatus }) {
  const { t } = useTranslation('https')
  const s = cert.ocsp_status
  if (!s || s === 'no_responder') return null
  const when = (iso?: string) => (iso ? formatDateTime(new Date(iso)) : '-')
  const opts = {
    checked: when(cert.ocsp_fetched_at),
    next: when(cert.ocsp_next_update),
  }
  const [label, hint] = {
    good: [t('certTable.ocspGood'), t('certTable.ocspGoodHint', opts)],
    revoked: [t('certTable.ocspRevoked'), t('certTable.ocspRevokedHint')],
    stale: [t('certTable.ocspStale'), t('certTable.ocspStaleHint')],
    unknown: [t('certTable.ocspUnknown'), t('certTable.ocspUnknownHint')],
    no_staple: [t('certTable.ocspNoStaple'), t('certTable.ocspNoStapleHint')],
  }[s]
  return (
    <Badge variant={ocspVariant[s]} title={hint} data-testid="cert-ocsp-badge">
      {label}
    </Badge>
  )
}

// One line per domain: name, one status chip, expiry, Renew now. Uploading
// a certificate of your own is a collapsed action so it stays out of the way.
function CertificateRow({ row }: { row: CertificateCenterRow }) {
  useTranslation('certStatus', { useSuspense: false })
  const { t } = useTranslation('https')
  const { t: ts } = useTranslation('settings')
  const { t: td } = useTranslation('domains')
  const [ownOpen, setOwnOpen] = useState(false)
  const { domain, appName, cert } = row
  const internal = cert ? isInternalCert(cert) : false
  const proxyManaged = cert
    ? isProxyManagedCert(cert)
    : row.tlsOwner === 'proxy'
  const renewalBadge = cert ? certRenewalBadge(cert) : null
  // Only a kind the server reports maps to a brand, never a guessed issuer.
  const issuerSlug =
    cert?.kind === 'letsencrypt' || cert?.kind === 'internal' ? cert.kind : null
  const canOwn = Boolean(appName) && !proxyManaged

  let chip = (
    <Badge variant="muted">{ts('certificatesPage.table.notIssued')}</Badge>
  )
  if (renewalBadge) {
    chip = (
      <Badge variant="destructive" title={renewalBadge.hint}>
        {renewalBadge.label}
      </Badge>
    )
  } else if (cert && internal && cert.status !== 'expired') {
    chip = (
      <Badge variant="muted" title={t('certTable.internalHint')}>
        {t('certTable.internalBadge')}
      </Badge>
    )
  } else if (cert) {
    chip = (
      <Badge variant={certStatusMeta[cert.status].variant}>
        {certStatusMeta[cert.status].label}
      </Badge>
    )
  } else if (proxyManaged) {
    chip = <Badge variant="info">{t('certTable.proxyBadge')}</Badge>
  }

  const nameClass = 'truncate font-mono text-sm font-medium text-foreground'
  return (
    <div data-list-row className="py-2.5">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="flex min-w-0 flex-1 basis-56 items-center gap-2">
          {appName ? (
            <Link
              to="/apps/$name/domains/$domain"
              params={{ name: appName, domain }}
              className={`${nameClass} hover:underline`}
              title={td('detail.openDomain', { domain })}
            >
              {domain}
            </Link>
          ) : (
            <Link
              to="/domains/$domain"
              params={{ domain }}
              search={{ app: '' }}
              className={`${nameClass} hover:underline`}
            >
              {domain}
            </Link>
          )}
          {row.origin ? (
            <LazyCloudflareBadge row={row.origin} withHubLink />
          ) : null}
          {appName ? null : (
            <Badge variant="muted">{ts('certificatesPage.table.noApp')}</Badge>
          )}
        </div>
        {issuerSlug ? <BrandBadge slug={issuerSlug} size="xs" /> : null}
        {chip}
        {cert && !internal ? (
          <ValidityBar
            notBefore={cert.not_before}
            notAfter={cert.not_after}
            state={certLifecycle(cert.status, cert.not_after, 0).state}
          />
        ) : null}
        {cert ? <OcspBadge cert={cert} /> : null}
        <span
          className="w-28 text-xs text-muted-foreground"
          title={cert?.not_after}
        >
          {cert && !internal ? certExpiryDate(cert.not_after) : '-'}
        </span>
        <div className="ml-auto flex flex-wrap items-center gap-2">
          {internal ? (
            <Link to="/domains" className="text-xs underline">
              {t('certTable.getTrusted')}
            </Link>
          ) : null}
          {appName && !proxyManaged && (!cert || cert.source === 'acme') ? (
            <RenewCertificateButton appName={appName} domain={domain} />
          ) : null}
          {proxyManaged ? (
            <Link to="/network/proxy" className="text-xs underline">
              {t('certTable.proxyLink')}
            </Link>
          ) : null}
          {canOwn ? (
            <Button
              type="button"
              size="xs"
              variant="ghost"
              aria-expanded={ownOpen}
              onClick={() => {
                setOwnOpen((o) => !o)
              }}
            >
              {t('certTable.useOwn')}
            </Button>
          ) : null}
        </div>
      </div>
      {canOwn && appName && ownOpen ? (
        <div className="pt-2">
          <DomainTLSCertControl appName={appName} domain={domain} />
        </div>
      ) : null}
    </div>
  )
}

function isRenewable({ appName, cert, tlsOwner }: CertificateCenterRow) {
  const proxy = cert ? isProxyManagedCert(cert) : tlsOwner === 'proxy'
  return Boolean(appName) && !proxy && (!cert || cert.source === 'acme')
}

// One domain at a time, and the first rate limit ends the run: more requests would only extend it.
export function RetryStalledButton({
  rows: all,
}: {
  rows: CertificateCenterRow[]
}) {
  const rows = all.filter(
    (r) => r.cert?.renewal === 'stalled' && isRenewable(r),
  )
  const { t } = useTranslation('https')
  const queryClient = useQueryClient()
  const [done, setDone] = useState<number | null>(null)

  async function retryAll() {
    let ok = 0
    const failed: string[] = []
    let limited = false
    for (const [i, { appName, domain }] of rows.entries()) {
      setDone(i)
      try {
        const result = await renewDomainCertificate(appName ?? '', domain)
        ok++
        limited = /rate.?limit/i.test(result.previous_error ?? '')
      } catch (error) {
        failed.push(domain)
        limited = error instanceof ApiError && error.status === 429
      }
      if (limited) break
    }
    setDone(null)
    void queryClient.invalidateQueries({ queryKey: certificatesKeys.all })
    toast.add({
      title: t('certTable.retryDone', { ok, total: rows.length }),
      description: [
        limited ? t('certTable.retryLimited') : '',
        failed.length
          ? t('certTable.retryFailed', { domains: failed.join(', ') })
          : '',
      ]
        .filter(Boolean)
        .join(' '),
      type: limited || failed.length ? 'error' : 'success',
    })
  }

  if (rows.length < 2) return null

  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      disabled={done !== null}
      onClick={() => {
        void retryAll()
      }}
    >
      {done === null
        ? t('certTable.retryStalled', { total: rows.length })
        : t('certTable.retrying', { current: done + 1, total: rows.length })}
    </Button>
  )
}

export function CertificateCenterTable({
  rows,
}: {
  rows: CertificateCenterRow[]
}) {
  const { t } = useTranslation('settings')
  const {
    setContainer: setListContainer,
    hintOpen,
    closeHint,
  } = useListKeyboard<HTMLDivElement>()
  if (rows.length === 0) {
    return (
      <EmptyState
        className="gap-2 border-0 bg-transparent py-4"
        icon={<ShieldCheckGlassIcon className="size-6 text-tone-success" />}
        title={t('certificatesPage.empty.title')}
        description={t('certificatesPage.empty.body')}
        action={<EmptyNextAction next="apps" />}
      />
    )
  }

  return (
    <>
      <div className="mb-2 flex justify-end empty:hidden">
        <RetryStalledButton rows={rows} />
      </div>
      <ListKeyboardHint open={hintOpen} onClose={closeHint} />
      <div
        ref={setListContainer}
        className="divide-y divide-border rounded-lg border border-border bg-card px-4"
      >
        {rows.map((row) => (
          <CertificateRow key={row.domain} row={row} />
        ))}
      </div>
    </>
  )
}
