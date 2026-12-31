import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ApiError } from '../../lib/apiError'
import { servedCommands } from '../../lib/certHub'
import { activeClient } from '../../lib/cliCommand'
import { formatDateTime } from '@/lib/formatDate'
import {
  servedQueryOptions,
  useCheckServed,
  type ServedHost,
  type ServedStatus,
} from '../../queries/tlsServed'
import { CommandBlock } from '../ui/code-block'
import { RuntimeNumberSettings } from './RuntimeNumberSettings'

const SETTING_KEYS = [
  'tls.served_check.interval_minutes',
  'tls.served_check.timeout_seconds',
  'tls.served_check.max_hosts',
]

const VARIANT: Record<ServedStatus, 'success' | 'warning' | 'destructive'> = {
  ok: 'success',
  expiring: 'warning',
  mismatch: 'destructive',
  handshake_error: 'destructive',
  not_covered: 'destructive',
}

const ISO_TIME =
  /\d{4}-\d\d-\d\dT\d\d:\d\d(?::\d\d(?:\.\d+)?)?(?:Z|[+-]\d\d:\d\d)/g

// The server writes times into the detail text in ISO form.
const readableDetail = (detail = '') =>
  detail.replace(ISO_TIME, (iso) => formatDateTime(iso, undefined, iso))

function StatusBadge({ status }: { status: ServedStatus }) {
  const { t } = useTranslation('https')
  return <Badge variant={VARIANT[status]}>{t(`served.status.${status}`)}</Badge>
}

function CheckNow() {
  const { t } = useTranslation('https')
  const check = useCheckServed()
  const cooling = check.error instanceof ApiError && check.error.status === 429
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        writeAction
        disabled={check.isPending}
        onClick={() => {
          check.mutate()
        }}
      >
        {check.isPending ? t('served.checking') : t('served.checkNow')}
      </Button>
      {check.isError ? (
        <p role="alert" className="basis-full text-xs text-tone-danger">
          {cooling ? t('served.cooldown') : check.error.message}
        </p>
      ) : null}
    </>
  )
}

/** Compact summary of the last handshake against every routed host. */
export function ServedCheckCard({
  onOpenHost,
}: {
  onOpenHost: (host: string) => void
}) {
  const { t } = useTranslation('https')
  const report = useQuery(servedQueryOptions())
  const [settingsOpen, setSettingsOpen] = useState(false)
  const data = report.data
  const hosts = data?.hosts ?? []
  const problems = hosts.filter((h) => h.status !== 'ok')
  const expiring = problems.filter((h) => h.status === 'expiring').length
  const differs = problems.length - expiring
  return (
    <section
      aria-labelledby="served-check-title"
      className="rounded-lg border border-border bg-card px-3 py-2"
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h2 id="served-check-title" className="text-sm font-semibold">
          {t('served.title')}
        </h2>
        {data?.checked_at ? (
          <Badge
            variant={
              differs > 0 ? 'destructive' : expiring > 0 ? 'warning' : 'success'
            }
          >
            {differs > 0
              ? t('served.problems', { count: differs })
              : expiring > 0
                ? t('served.expiringCount', { count: expiring })
                : t('served.allOk')}
          </Badge>
        ) : null}
        {report.isError ? (
          <LoadError
            error={report.error}
            onRetry={() => void report.refetch()}
          />
        ) : null}
        <p className="text-xs text-muted-foreground">
          {data?.checked_at
            ? t('served.checkedAt', {
                when: formatDateTime(data.checked_at),
              })
            : data
              ? t('served.never')
              : t('served.loading')}
          {data
            ? ` ${
                data.interval_minutes > 0
                  ? t('served.every', { count: data.interval_minutes })
                  : t('served.scheduleOff')
              }`
            : null}
        </p>
        <span className="ml-auto flex flex-wrap items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="ghost"
            aria-expanded={settingsOpen}
            onClick={() => {
              setSettingsOpen((o) => !o)
            }}
          >
            {t('served.settings')}
          </Button>
          <CheckNow />
        </span>
      </div>
      {data?.skipped ? (
        <p className="text-xs text-tone-warning">
          {t('served.skipped', { count: data.skipped })}
        </p>
      ) : null}
      {problems.length > 0 ? (
        <ul className="mt-1 max-h-40 divide-y divide-border overflow-y-auto text-xs">
          {problems.map((h) => (
            <li key={h.host} className="flex flex-wrap items-center gap-2 py-1">
              <Button
                variant="ghost"
                size="sm"
                className="h-auto max-w-full font-mono break-all whitespace-normal"
                onClick={() => {
                  onOpenHost(h.host)
                }}
              >
                {h.host}
              </Button>
              <StatusBadge status={h.status} />
              <span className="min-w-0 basis-full break-words text-muted-foreground sm:flex-1 sm:basis-0">
                {readableDetail(h.detail)}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
      {settingsOpen ? (
        <>
          <RuntimeNumberSettings keys={SETTING_KEYS} />
          {servedCommands(activeClient()).map((c) => (
            <CommandBlock
              key={c.id}
              code={c.command}
              wrap
              className="mt-2 p-1.5 text-xs"
            />
          ))}
        </>
      ) : null}
    </section>
  )
}

function HostFacts({ host }: { host: ServedHost }) {
  const { t } = useTranslation('https')
  const expected = [t(`served.source.${host.expected}`), host.cert_name]
    .filter(Boolean)
    .join(' ')
  const served = host.fingerprint
    ? [
        host.issuer,
        host.fingerprint.slice(0, 12),
        host.not_after ? formatDateTime(host.not_after) : '',
      ]
        .filter(Boolean)
        .join(', ')
    : t('served.nothing')
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
      <dt className="text-muted-foreground">{t('served.expected')}</dt>
      <dd className="min-w-0 break-words">{expected}</dd>
      <dt className="text-muted-foreground">{t('served.served')}</dt>
      <dd className="min-w-0 break-words">{served}</dd>
      {host.detail ? (
        <>
          <dt className="text-muted-foreground">{t('served.detail')}</dt>
          <dd className="min-w-0 break-words">{readableDetail(host.detail)}</dd>
        </>
      ) : null}
    </dl>
  )
}

/** One host's row in the certificate detail sheet. */
export function ServedHostRow({ domain }: { domain: string }) {
  const { t } = useTranslation('https')
  const report = useQuery(servedQueryOptions())
  const host = report.data?.hosts?.find((h) => h.host === domain.toLowerCase())
  if (report.isError && !report.data) {
    return (
      <LoadError
        title={t('served.title')}
        error={report.error}
        onRetry={() => void report.refetch()}
      />
    )
  }
  if (!report.data) return null
  return (
    <section aria-label={t('served.title')} className="space-y-1.5">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-xs font-semibold">{t('served.title')}</h3>
        {host ? <StatusBadge status={host.status} /> : null}
        <span className="ml-auto flex flex-wrap items-center gap-2">
          <CheckNow />
        </span>
      </div>
      {host ? (
        <HostFacts host={host} />
      ) : (
        <p className="text-xs text-muted-foreground">
          {t('served.hostUnchecked')}
        </p>
      )}
    </section>
  )
}

// ref: f6b23fbd3754
