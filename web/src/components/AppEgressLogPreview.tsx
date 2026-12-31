import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import {
  bucketEgressLog,
  classifyEgressLog,
  type EgressLogEntry,
} from '../lib/egressLog'
import { isHiddenLoadError } from '../lib/apiError'
import { formatDateTime } from '../lib/formatDate'
import { useAppEgressLog } from '../queries/appEgress'
import { useAppEgressReport } from '../queries/appEgressReport'
import { LoadError } from './LoadError'

const BUCKETS = 32
const BAR_HEIGHT = 40

// Connections the sidecar dropped, then the saved lookups a deny policy would have blocked.
export function AppEgressLogPreview({ appName }: { appName: string }) {
  return (
    <div className="space-y-3">
      <DeniedConnections appName={appName} />
      <LookupLog appName={appName} />
    </div>
  )
}

// Counted by destination, so it works however the app resolves names.
function DeniedConnections({ appName }: { appName: string }) {
  const { t } = useTranslation('network')
  const log = useAppEgressLog(appName)
  const denied = log.data?.denied ?? []
  // A failed read must not look like "nothing blocked".
  if (!log.data && log.error && !isHiddenLoadError(log.error)) {
    return (
      <LoadError
        error={log.error}
        onRetry={() => {
          void log.refetch()
        }}
      />
    )
  }
  if (denied.length === 0) return null
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2">
        <Badge variant="warning">
          {t('egress.log.deniedCount', { total: denied.length })}
        </Badge>
        <p className="text-xs text-muted-foreground">
          {t('egress.log.deniedHint')}
        </p>
      </div>
      <div className="max-h-64 overflow-auto">
        <table className="w-full text-sm">
          <caption className="sr-only">{t('egress.log.deniedTitle')}</caption>
          <thead className="text-left text-xs text-muted-foreground">
            <tr>
              <th scope="col" className="py-1 pr-3 font-medium">
                {t('egress.log.columns.time')}
              </th>
              <th scope="col" className="py-1 pr-3 font-medium">
                {t('egress.log.columns.destination')}
              </th>
              <th scope="col" className="py-1 text-right font-medium">
                {t('egress.log.columns.count')}
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {denied.map((d) => (
              <tr key={`${d.host}:${String(d.port)}/${d.proto}`}>
                <td className="py-1 pr-3 whitespace-nowrap tabular-nums">
                  {formatDateTime(d.last_seen)}
                </td>
                <td className="py-1 pr-3 font-mono break-all">
                  {d.host}:{d.port}/{d.proto}
                </td>
                <td className="py-1 text-right tabular-nums">{d.count}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

// Saved lookups, marked with what a deny policy would have blocked.
function LookupLog({ appName }: { appName: string }) {
  const { t } = useTranslation('network')
  const log = useAppEgressLog(appName)
  const report = useAppEgressReport(appName)
  const [blockedOnly, setBlockedOnly] = useState(true)

  const error = log.error ?? report.error
  // DeniedConnections already shows this failure with a retry.
  if (!log.data && log.error && !isHiddenLoadError(log.error)) return null
  if (error) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{error.message}</AlertDescription>
      </Alert>
    )
  }
  if (!log.data || !report.data) return <Skeleton className="h-24 w-full" />

  const names = report.data.names
  const entries = classifyEgressLog(
    log.data.records,
    new Set(names.map((n) => n.name)),
    new Set(names.filter((n) => n.would_deny).map((n) => n.name)),
  )
  const blocked = entries.filter((e) => e.blocked)
  const rows = blockedOnly ? blocked : entries

  if (entries.length === 0 || (blockedOnly && blocked.length === 0)) {
    const off = log.data.retention_hours === 0
    const empty = off ? 'off' : entries.length === 0 ? 'none' : 'clear'
    return (
      <EmptyState
        compact
        icon={<CircleCheckGlassIcon className="size-5" />}
        title={t(`egress.log.empty.${empty}.title`)}
        description={t(`egress.log.empty.${empty}.body`)}
        action={
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={log.isFetching}
            onClick={() => {
              if (empty === 'clear') setBlockedOnly(false)
              else {
                void log.refetch()
                void report.refetch()
              }
            }}
          >
            {t(
              empty === 'clear'
                ? 'egress.log.showAll'
                : 'egress.log.checkAgain',
            )}
          </Button>
        }
      />
    )
  }

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Badge variant="warning">
            {t('egress.log.blockedCount', { total: blocked.length })}
          </Badge>
          <Badge variant="success">
            {t('egress.log.allowedCount', {
              total: entries.length - blocked.length,
            })}
          </Badge>
        </div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-pressed={blockedOnly}
          onClick={() => setBlockedOnly((v) => !v)}
        >
          {t('egress.log.blockedOnly')}
        </Button>
      </div>
      <Timeline entries={entries} label={t('egress.log.chartLabel')} />
      <div className="max-h-64 overflow-auto">
        <table className="w-full text-sm">
          <caption className="sr-only">{t('egress.log.toggle')}</caption>
          <thead className="text-left text-xs text-muted-foreground">
            <tr>
              <th scope="col" className="py-1 pr-3 font-medium">
                {t('egress.log.columns.time')}
              </th>
              <th scope="col" className="py-1 pr-3 font-medium">
                {t('egress.report.columns.name')}
              </th>
              <th scope="col" className="py-1 font-medium">
                {t('egress.report.columns.verdict')}
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {rows.map((e, i) => (
              <tr key={`${e.seen_at}:${e.host}:${String(i)}`}>
                <td className="py-1 pr-3 whitespace-nowrap tabular-nums">
                  {formatDateTime(e.seen_at)}
                </td>
                <td className="py-1 pr-3 font-mono break-all">{e.host}</td>
                <td className="py-1">
                  <Badge variant={e.blocked ? 'warning' : 'success'}>
                    {e.blocked
                      ? t('egress.report.denied')
                      : t('egress.report.allowed')}
                  </Badge>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="text-xs text-muted-foreground">
        {t('egress.log.window', { hours: log.data.retention_hours })}
      </p>
    </div>
  )
}

function Timeline({
  entries,
  label,
}: {
  entries: EgressLogEntry[]
  label: string
}) {
  const buckets = bucketEgressLog(entries, BUCKETS)
  const peak = Math.max(...buckets.map((b) => b.allowed + b.blocked))
  const unit = BAR_HEIGHT / peak
  return (
    <svg
      role="img"
      aria-label={label}
      viewBox={`0 0 ${String(BUCKETS * 4)} ${String(BAR_HEIGHT)}`}
      preserveAspectRatio="none"
      className="h-10 w-full"
    >
      {buckets.map((b, i) => (
        <g key={i}>
          <rect
            x={i * 4}
            width={3}
            y={BAR_HEIGHT - b.blocked * unit}
            height={b.blocked * unit}
            className="fill-tone-warning-solid"
          />
          <rect
            x={i * 4}
            width={3}
            y={BAR_HEIGHT - (b.blocked + b.allowed) * unit}
            height={b.allowed * unit}
            className="fill-tone-success-solid"
          />
        </g>
      ))}
    </svg>
  )
}

// ref: e84e8c30e679
