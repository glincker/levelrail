import { useCallback, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  ListGlassIcon,
  PlugGlassIcon,
  RadarGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Summary } from '@/components/ui/summary'
import { serverAddressQueryOptions } from '@/queries/serverAddress'
import type { DnsZone } from '@/types/dns'
import { ProviderSheet } from '../platform/dns-providers/ProviderSheet'
import {
  hostKey,
  PROVIDER_IDS,
  type ProviderId,
} from '../platform/dns-providers/providers'
import { useProviderStates } from '../platform/dns-providers/useProviderStates'
import { DnsHostTile } from './DnsHostChip'
import { normalizeDomain } from './dnsSetup'
import { useCopy } from './useCopy'
import { TruncatedText } from '@/components/ui/TruncatedText'

export type DnsEmptyKind = 'noDomains' | 'noProvider' | 'noZones'

const BENEFITS = [
  { key: 'records', Icon: ListGlassIcon },
  { key: 'propagation', Icon: RadarGlassIcon },
  { key: 'goLive', Icon: ShieldCheckGlassIcon },
] as const

/** Records, wire and server in the dashboard's own flat style; decorative only. */
function DnsEmptyArt() {
  return (
    <svg
      viewBox="0 0 120 72"
      className="h-16 w-28 shrink-0"
      fill="none"
      aria-hidden="true"
    >
      <rect
        x="4"
        y="14"
        width="40"
        height="44"
        rx="6"
        className="fill-muted stroke-border"
      />
      <g
        className="stroke-muted-foreground"
        strokeWidth="2"
        strokeLinecap="round"
      >
        <path d="M12 26H36" />
        <path d="M12 36H30" />
        <path d="M12 46H34" />
      </g>
      <path
        d="M46 36H76"
        className="stroke-primary"
        strokeWidth="1.5"
        strokeDasharray="3 3"
      />
      <circle cx="61" cy="36" r="3" className="fill-primary" />
      <rect
        x="78"
        y="18"
        width="38"
        height="16"
        rx="4"
        className="fill-card stroke-border"
      />
      <rect
        x="78"
        y="38"
        width="38"
        height="16"
        rx="4"
        className="fill-card stroke-border"
      />
      <circle cx="86" cy="26" r="2" className="fill-tone-success" />
      <circle cx="86" cy="46" r="2" className="fill-tone-success" />
    </svg>
  )
}

/** "I manage DNS elsewhere": the records to add at any host for a typed domain, each copyable. */
function ElsewhereRecords({ initialDomain }: { initialDomain: string }) {
  const { t } = useTranslation('dns')
  const [raw, setRaw] = useState(initialDomain)
  const [domain, setDomain] = useState(normalizeDomain(initialDomain))
  const [invalid, setInvalid] = useState(false)
  const { copied, copy } = useCopy()
  const addr = useQuery({
    ...serverAddressQueryOptions(domain),
    enabled: domain !== '',
  })
  const records = addr.data?.records ?? []

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const next = normalizeDomain(raw)
    setInvalid(next === '')
    if (next) setDomain(next)
  }

  return (
    <details className="group rounded-lg border border-border bg-card px-3 py-2">
      <Summary className="text-sm font-medium">
        {t('emptyState.elsewhere.title')}
      </Summary>
      <div className="mt-2 space-y-2">
        <form onSubmit={submit} className="flex flex-wrap items-end gap-2">
          <div className="min-w-48 flex-1 space-y-1">
            <Label htmlFor="dns-elsewhere-domain" className="text-xs">
              {t('emptyState.elsewhere.domainLabel')}
            </Label>
            <Input
              id="dns-elsewhere-domain"
              value={raw}
              placeholder={t('emptyState.elsewhere.placeholder')}
              spellCheck={false}
              autoComplete="off"
              aria-invalid={invalid || undefined}
              aria-describedby={invalid ? 'dns-elsewhere-error' : undefined}
              onChange={(e) => setRaw(e.target.value)}
            />
          </div>
          <Button type="submit" size="sm" variant="outline">
            {t('emptyState.elsewhere.show')}
          </Button>
        </form>
        {invalid ? (
          <p
            id="dns-elsewhere-error"
            role="alert"
            className="text-xs text-tone-danger"
          >
            {t('emptyState.elsewhere.invalid')}
          </p>
        ) : null}
        {domain && addr.isPending ? (
          <p className="text-xs text-muted-foreground">
            {t('emptyState.elsewhere.loading')}
          </p>
        ) : null}
        {addr.isError ? (
          <p role="alert" className="text-xs text-tone-danger">
            {t('emptyState.elsewhere.failed')}
          </p>
        ) : null}
        {addr.isSuccess && records.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('emptyState.elsewhere.none')}
          </p>
        ) : null}
        {records.length > 0 ? (
          <ul
            aria-label={t('emptyState.elsewhere.listLabel', { domain })}
            className="divide-y divide-border rounded-md border border-border"
          >
            {records.map((r) => {
              const id = `${r.type}-${r.name}-${r.value}`
              const done = copied === id
              return (
                <li
                  key={id}
                  className="flex items-center gap-2 px-2 py-1.5 text-xs"
                >
                  <Badge variant="outline" className="w-14 justify-center">
                    {r.type}
                  </Badge>
                  <TruncatedText
                    as="span"
                    text={r.name}
                    className="w-28 truncate font-mono"
                  />
                  <TruncatedText
                    as="span"
                    text={r.value}
                    className="min-w-0 flex-1 truncate font-mono text-muted-foreground"
                  />
                  {r.alternative ? (
                    <Badge variant="muted">
                      {t('emptyState.elsewhere.alternative')}
                    </Badge>
                  ) : null}
                  <Button
                    size="icon-xs"
                    variant="ghost"
                    aria-label={t('emptyState.elsewhere.copy', {
                      type: r.type,
                      name: r.name,
                    })}
                    onClick={() => copy(id, r.value)}
                  >
                    {done ? (
                      <CheckGlassIcon className="size-3.5 text-tone-success" />
                    ) : (
                      <CopyGlassIcon className="size-3.5" />
                    )}
                  </Button>
                </li>
              )
            })}
          </ul>
        ) : null}
        <span className="sr-only" role="status">
          {copied ? t('emptyState.elsewhere.copied') : ''}
        </span>
      </div>
    </details>
  )
}

/** DnsEmptyState explains what DNS management gives and starts the right next step for each empty case. */
export default function DnsEmptyState({
  kind,
  zones,
  firstDomain,
  refetchZones,
}: {
  kind: DnsEmptyKind
  zones: DnsZone[]
  firstDomain: string
  refetchZones: () => Promise<DnsZone[] | undefined>
}) {
  const { t } = useTranslation('dns')
  const { t: tp } = useTranslation('dnsProviders')
  const navigate = useNavigate()
  const [testErrors, setTestErrors] = useState<
    Partial<Record<ProviderId, string>>
  >({})
  const { states } = useProviderStates(testErrors)
  const [sheet, setSheet] = useState<ProviderId | null>(null)
  const onTestResult = useCallback(
    (id: ProviderId, error: string | null) =>
      setTestErrors((prev) => {
        const next = { ...prev }
        if (error) next[id] = error
        else delete next[id]
        return next
      }),
    [],
  )

  return (
    <section
      aria-labelledby="dns-empty-title"
      className="space-y-3 rounded-xl border border-border bg-card p-4"
    >
      <div className="flex flex-wrap items-center gap-4">
        <DnsEmptyArt />
        <div className="min-w-0 flex-1 space-y-0.5">
          <h2 id="dns-empty-title" className="text-base font-semibold">
            {t(`emptyState.${kind}.title`)}
          </h2>
          <p className="text-sm text-muted-foreground">
            {t(`emptyState.${kind}.body`)}
          </p>
        </div>
        {kind === 'noDomains' ? (
          <Button
            size="sm"
            render={<Link to="/domains" />}
            nativeButton={false}
          >
            {t('emptyState.noDomains.action')}
          </Button>
        ) : kind === 'noProvider' ? (
          <Button size="sm" onClick={() => setSheet('cloudflare')}>
            <PlugGlassIcon size="1.2em" />
            {t('emptyState.noProvider.action', {
              provider: tp('providers.cloudflare'),
            })}
          </Button>
        ) : null}
      </div>

      <ul className="grid gap-2 sm:grid-cols-3">
        {BENEFITS.map(({ key, Icon }) => (
          <li key={key} className="flex items-center gap-2 text-sm">
            <span className="flex size-7 shrink-0 items-center justify-center rounded-md bg-muted text-primary">
              <Icon className="size-4" aria-hidden="true" />
            </span>
            {t(`emptyState.benefits.${key}`)}
          </li>
        ))}
      </ul>

      {kind !== 'noZones' ? (
        <ul
          aria-label={t('emptyState.providersLabel')}
          className="grid grid-cols-2 gap-2 sm:grid-cols-4 lg:grid-cols-7"
        >
          {PROVIDER_IDS.map((id) => (
            <li key={id}>
              <button
                type="button"
                aria-label={t('emptyState.connectProvider', {
                  provider: tp(`providers.${id}`),
                })}
                className="flex w-full items-center gap-2 rounded-lg border border-border bg-background p-2 text-left text-xs font-medium transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none motion-reduce:transition-none"
                onClick={() => setSheet(id)}
              >
                <DnsHostTile provider={hostKey(id)} size="sm" />
                <span
                  className="min-w-0 truncate"
                  title={tp(`providers.${id}`)}
                >
                  {tp(`providers.${id}`)}
                </span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}

      {/* Keyed so the prefill follows the domains list once it loads. */}
      <ElsewhereRecords key={firstDomain} initialDomain={firstDomain} />

      <ProviderSheet
        id={sheet}
        state={sheet ? states[sheet] : null}
        zones={zones}
        refetchZones={refetchZones}
        onOpenZone={(z) => {
          setSheet(null)
          void navigate({ to: '/dns/$zone', params: { zone: z.name } })
        }}
        onClose={() => setSheet(null)}
        onTestResult={onTestResult}
      />
    </section>
  )
}

// ref: e4b9688e513c
