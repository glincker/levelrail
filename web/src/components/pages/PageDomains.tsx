import {
  lazy,
  Suspense,
  useEffect,
  useRef,
  useState,
  type FormEvent,
} from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CopyGlassIcon,
  GlobeGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import { DomainStepper } from './DomainStepper'
import { DnsConnectPopover } from '../dns/DnsConnectPopover'
import { DomainDnsFix } from '../dns/DomainDnsFix'
import { providerLabel } from '../dns/dnsSetup'
import { useAbilities } from '../../hooks/useAbilities'
import { detectDnsProvider } from '../../queries/domainDns'
import { CertTruthBadge } from '../CertTruthBadge'
import { ProxyHandledTlsBadge } from '../ProxyDomainStatus'
import { appKeys } from '../../queries/apps'
import { useCertificates } from '../../queries/certificates'
import type { AppDetail } from '../../types/appDetail'
import {
  addSiteDomain,
  removeSiteDomain,
  fetchSiteDomainStatus,
  type SiteDomainSetup,
} from '../../queries/pagesSites'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { useDomainUrl } from '../overview/useAppUrl'

const DomainChecklist = lazy(() => import('./DomainChecklist'))

// Poll cadence while a domain waits for DNS; tunable per build.
const POLL_MS = Number(import.meta.env.VITE_PAGES_DOMAIN_POLL_MS ?? 5000)

function CopyCell({
  value,
  label,
}: Readonly<{ value: string; label: string }>) {
  const { copied, copy } = useCopyToClipboard()
  return (
    <span className="flex min-w-0 items-center gap-1">
      <code className="truncate font-mono text-xs">
        <ClipReveal text={value} />
        {value}
      </code>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={label}
        onClick={() => copy(value)}
      >
        {copied ? (
          <CircleCheckGlassIcon className="size-4" aria-hidden="true" />
        ) : (
          <CopyGlassIcon className="size-4" aria-hidden="true" />
        )}
      </Button>
    </span>
  )
}

/** Connect the zone's DNS host in place, then add again so the server writes the record. */
function ManualDnsAction({
  name,
  domain,
  onSetup,
  onFixed,
}: Readonly<{
  name: string
  domain: string
  onSetup: (next: SiteDomainSetup) => void
  onFixed: () => void
}>) {
  const { t } = useTranslation('pagesSites')
  const { can } = useAbilities()
  const det = useQuery({
    queryKey: ['dns-setup', 'detect', domain],
    queryFn: ({ signal }) => detectDnsProvider(domain, signal),
    staleTime: 60_000,
    retry: false,
  }).data
  const readd = useMutation({
    meta: { errorToast: false },
    mutationFn: () => addSiteDomain(name, domain),
    onSuccess: onSetup,
  })
  const { mutate } = readd
  // Only a connection made here re-adds; an already connected zone gets the fix button.
  const wasDisconnected = useRef(false)
  useEffect(() => {
    if (det?.connected === false) wasDisconnected.current = true
    else if (det?.connected && wasDisconnected.current) {
      wasDisconnected.current = false
      mutate()
    }
  }, [det?.connected, mutate])

  if (readd.isPending) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('domains.adding')}
      </p>
    )
  }
  if (readd.isError) {
    return (
      <Alert variant="destructive" role="alert">
        <AlertDescription>{readd.error.message}</AlertDescription>
      </Alert>
    )
  }
  if (det?.connected) {
    return <DomainDnsFix app={name} domain={domain} onFixed={onFixed} />
  }
  if (det?.provider !== 'cloudflare' || !can('root')) return null
  const label = providerLabel(det.provider)
  return (
    <DnsConnectPopover provider={det.provider} label={label}>
      {t('connectAction', { ns: 'dnsSetup', provider: label })}
    </DnsConnectPopover>
  )
}

function SetupCard({
  name,
  setup,
  onSetup,
}: Readonly<{
  name: string
  setup: SiteDomainSetup
  onSetup: (next: SiteDomainSetup) => void
}>) {
  const { t } = useTranslation('pagesSites')
  const [polling, setPolling] = useState(false)
  const status = useQuery({
    queryKey: ['static-sites', 'domain-status', name, setup.domain],
    queryFn: ({ signal }) => fetchSiteDomainStatus(name, setup.domain, signal),
    enabled: polling,
    retry: false,
    refetchInterval: (q) =>
      q.state.data?.verified && q.state.data.cert === 'issued'
        ? false
        : POLL_MS,
  })
  const current = status.data ?? setup
  const done = current.verified && current.cert === 'issued'

  return (
    <div className="space-y-2 border-t border-border pt-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono text-sm font-medium">{setup.domain}</span>
        <Badge variant="outline">{t(`domains.mode.${setup.mode}`)}</Badge>
        <DomainStepper
          dnsOk={current.verified}
          certOk={current.cert === 'issued'}
        />
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="ml-auto"
          disabled={polling || done}
          onClick={() => setPolling(true)}
        >
          {polling && !done ? t('domains.checking') : t('domains.verify')}
        </Button>
      </div>
      {setup.mode === 'manual' && !done ? (
        <ManualDnsAction
          name={name}
          domain={setup.domain}
          onSetup={onSetup}
          onFixed={() => setPolling(true)}
        />
      ) : null}
      {setup.mode === 'manual' && setup.records.length > 0 ? (
        <div className="overflow-x-auto">
          <table className="w-full table-fixed text-left text-sm">
            <caption className="sr-only">{t('domains.recordsLabel')}</caption>
            <thead className="text-xs text-muted-foreground">
              <tr>
                <th className="pr-3 font-normal">{t('domains.type')}</th>
                <th className="pr-3 font-normal">{t('domains.host')}</th>
                <th className="font-normal">{t('domains.value')}</th>
              </tr>
            </thead>
            <tbody>
              {setup.records.map((r) => (
                <tr key={`${r.type}-${r.name}-${r.value}`}>
                  <td className="pr-3 font-mono text-xs">{r.type}</td>
                  <td className="pr-3">
                    <CopyCell value={r.name} label={t('domains.copyHost')} />
                  </td>
                  <td>
                    <CopyCell value={r.value} label={t('domains.copyValue')} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
      {status.data?.diagnosis?.length ? (
        <Suspense fallback={null}>
          <DomainChecklist rows={status.data.diagnosis} />
        </Suspense>
      ) : null}
      {current.detail && !done ? (
        <p className="text-xs text-muted-foreground" aria-live="polite">
          {current.detail}
        </p>
      ) : null}
      {status.isError ? (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{t('domains.statusFailed')}</AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}

function DomainList({ app }: Readonly<{ app: AppDetail }>) {
  const { t } = useTranslation('pagesSites')
  const { data: certificates } = useCertificates()
  const queryClient = useQueryClient()
  const remove = useMutation({
    mutationFn: (d: string) => removeSiteDomain(app.name, d),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: appKeys.detail(app.name) }),
  })
  const [removing, setRemoving] = useState<string | null>(null)
  const domains = app.domains ?? []
  const toUrl = useDomainUrl()
  if (domains.length === 0) {
    return (
      <EmptyState
        compact
        icon={<GlobeGlassIcon className="size-6" />}
        title={t('domains.none')}
        action={
          <Button
            type="button"
            size="sm"
            onClick={() => document.getElementById('pages-domain')?.focus()}
          >
            {t('domains.add')}
          </Button>
        }
      />
    )
  }
  return (
    <ul className="divide-y divide-border rounded-md border border-border">
      {domains.map((d) => {
        const cert = certificates.find((c) => c.domain === d)
        return (
          <li
            key={d}
            className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2"
          >
            <a
              href={toUrl(d)}
              target="_blank"
              rel="noreferrer"
              className="font-mono text-sm underline-offset-2 hover:underline focus-visible:underline"
            >
              {d}
            </a>
            <DomainStepper dnsOk={Boolean(cert)} certOk={Boolean(cert)} />
            {cert ? (
              <CertTruthBadge cert={cert} />
            ) : (
              <ProxyHandledTlsBadge
                domain={d}
                fallback={
                  <Badge variant="muted">{t('domains.provisioning')}</Badge>
                }
              />
            )}
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              className="ml-auto"
              disabled={remove.isPending}
              aria-label={t('domains.remove', { domain: d })}
              onClick={() => setRemoving(d)}
            >
              <XGlassIcon className="size-4" aria-hidden="true" />
            </Button>
          </li>
        )
      })}
      {remove.data?.map((r) => (
        <li
          key={r.domain}
          className="px-3 py-1.5 text-xs text-destructive"
          role="alert"
        >
          {t('domains.dnsLeft', { domain: r.domain })}
          {r.message ? ` ${r.message}` : ''}
        </li>
      ))}
      {remove.isError ? (
        <li className="px-3 py-1.5 text-xs text-destructive" role="alert">
          {remove.error.message}
        </li>
      ) : null}
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null)
        }}
        title={t('domains.removeTitle', { domain: removing ?? '' })}
        description={t('domains.removeBody')}
        confirmLabel={t('domains.removeConfirm')}
        tone="destructive"
        onConfirm={() => {
          if (removing) remove.mutate(removing)
          setRemoving(null)
        }}
      />
    </ul>
  )
}

/** One card for a site's domains: current list with TLS and remove, then the three-step add flow. */
export function PageDomains({ app }: Readonly<{ app: AppDetail }>) {
  const name = app.name
  const { t } = useTranslation('pagesSites')
  const queryClient = useQueryClient()
  const [domain, setDomain] = useState('')
  const [setups, setSetups] = useState<SiteDomainSetup[]>([])
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const setup = await addSiteDomain(name, domain.trim().toLowerCase())
      setSetups((prev) => [
        setup,
        ...prev.filter((s) => s.domain !== setup.domain),
      ])
      setDomain('')
      await queryClient.invalidateQueries({ queryKey: appKeys.detail(name) })
    } catch (err) {
      setError(err instanceof Error ? err.message : t('domains.addFailed'))
    } finally {
      setBusy(false)
    }
  }

  const latest = setups[0]
  return (
    <div className="space-y-3 rounded-lg border border-border bg-card p-3">
      <DomainList app={app} />
      <form
        onSubmit={(e) => void submit(e)}
        className="flex flex-wrap items-end gap-2"
      >
        <div className="min-w-48 flex-1 space-y-1.5">
          <Label htmlFor="pages-domain">{t('domains.label')}</Label>
          <Input
            id="pages-domain"
            value={domain}
            placeholder={t('domains.placeholder')}
            disabled={busy}
            onChange={(e) => setDomain(e.target.value)}
          />
        </div>
        <Button type="submit" size="sm" disabled={busy || domain.trim() === ''}>
          {busy ? t('domains.adding') : t('domains.add')}
        </Button>
      </form>
      {error ? (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {latest ? (
        <SetupCard
          key={latest.domain}
          name={name}
          setup={latest}
          onSetup={(next) =>
            setSetups((prev) =>
              prev.map((p) => (p.domain === next.domain ? next : p)),
            )
          }
        />
      ) : null}
    </div>
  )
}
