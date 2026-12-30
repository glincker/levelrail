import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { LoadError } from './LoadError'
import { useCanWriteSensitive } from '../hooks/useCanWriteSensitive'
import { parseEgressPorts } from '../lib/egressRules'
import { formatDateTime } from '../lib/formatDate'
import {
  useEgressProposal,
  useSaveEgressProposal,
} from '../queries/egressProposal'

const OFF_REASONS = [
  'query_log_off',
  'privacy_counters_only',
  'persistence_off',
  'unavailable',
] as const

// Hosts seen in DNS, offered as allowlist entries. Nothing changes until saved.
export function EgressProposalPanel({
  appName,
}: Readonly<{ appName: string }>) {
  const { t } = useTranslation('network')
  const query = useEgressProposal(appName)
  const save = useSaveEgressProposal(appName)
  const canWrite = useCanWriteSensitive()
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set())
  const [ports, setPorts] = useState<Record<string, string>>({})
  const [early, setEarly] = useState(false)

  if (query.isError)
    return (
      <LoadError error={query.error} onRetry={() => void query.refetch()} />
    )
  const data = query.data
  if (!data) return <Skeleton className="h-12 w-full" />

  if (data.state === 'off') {
    const reason =
      OFF_REASONS.find((r) => r === data.off_reason) ?? 'unavailable'
    return (
      <p className="text-sm text-muted-foreground">
        {t(`egress.proposal.off.${reason}`)}
      </p>
    )
  }
  if (data.state === 'no_data')
    return (
      <p className="text-sm text-muted-foreground">
        {t('egress.proposal.noData')}
      </p>
    )

  const chosen = data.hosts.filter(
    (h) => !h.already_allowed && ticked.has(h.host),
  )
  const rules = chosen.flatMap((h) => {
    const parsed = parseEgressPorts(ports[h.host] ?? String(h.port))
    return parsed ? [{ host: h.host, ...parsed }] : []
  })
  const badPort = rules.length !== chosen.length
  const watching = data.state === 'watching'

  const toggle = (host: string, on: boolean) => {
    const next = new Set(ticked)
    if (on) next.add(host)
    else next.delete(host)
    setTicked(next)
  }

  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">
        {t('egress.proposal.window', {
          hours: data.covered_hours,
          days: data.days,
        })}{' '}
        {t('egress.proposal.cannotSee')}
      </p>
      {watching ? (
        <p className="text-sm">
          {t('egress.proposal.watching', {
            when: data.ready_at
              ? formatDateTime(new Date(data.ready_at))
              : t('egress.proposal.unknown'),
          })}
        </p>
      ) : null}
      {data.warnings.includes('retention_short') ? (
        <p className="text-sm">
          {t('egress.proposal.retentionShort', { hours: data.retention_hours })}
        </p>
      ) : null}
      {data.hosts.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('egress.proposal.noData')}
        </p>
      ) : (
        <ul className="max-h-80 divide-y divide-border overflow-auto">
          {data.hosts.map((h) => {
            const value = ports[h.host] ?? String(h.port)
            return (
              <li key={h.host} className="flex items-center gap-2 py-1.5">
                <Checkbox
                  checked={h.already_allowed || ticked.has(h.host)}
                  disabled={h.already_allowed || !canWrite}
                  aria-label={t('egress.proposal.tick', { host: h.host })}
                  onCheckedChange={(on) => {
                    toggle(h.host, on === true)
                  }}
                />
                <span className="min-w-0 flex-1">
                  <span className="block font-mono text-sm break-all">
                    {h.host}
                  </span>
                  <span className="block text-xs text-muted-foreground">
                    {h.already_allowed
                      ? t('egress.proposal.allowed')
                      : t('egress.proposal.lookups', { total: h.count })}
                  </span>
                </span>
                {h.already_allowed ? null : (
                  <Input
                    value={value}
                    inputMode="numeric"
                    className="w-28 font-mono"
                    aria-label={t('egress.proposal.portFor', { host: h.host })}
                    aria-invalid={!parseEgressPorts(value)}
                    onChange={(e) => {
                      setPorts({ ...ports, [h.host]: e.target.value })
                    }}
                  />
                )}
              </li>
            )
          })}
        </ul>
      )}
      {data.truncated > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('egress.proposal.truncated', { hidden: data.truncated })}
        </p>
      ) : null}
      {data.skipped.length > 0 ? (
        <p className="text-xs break-all text-muted-foreground">
          {t('egress.proposal.skipped', {
            names: data.skipped.map((s) => s.name).join(', '),
          })}
        </p>
      ) : null}
      {badPort ? (
        <p role="alert" className="text-sm text-destructive">
          {t('egress.rules.portsError')}
        </p>
      ) : null}
      {save.error ? (
        <p role="alert" className="text-sm text-destructive">
          {save.error.message}
        </p>
      ) : null}
      {canWrite && data.hosts.some((h) => !h.already_allowed) ? (
        <div className="space-y-2">
          <p className="text-xs text-muted-foreground">
            {t('egress.proposal.saveNote')}
          </p>
          {watching ? (
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={early}
                onCheckedChange={(on) => {
                  setEarly(on === true)
                }}
              />
              {t('egress.proposal.early')}
            </label>
          ) : null}
          <Button
            type="button"
            size="sm"
            writeAction
            disabled={
              rules.length === 0 ||
              badPort ||
              save.isPending ||
              (watching && !early)
            }
            onClick={() => {
              save.mutate(rules, {
                onSuccess: () => {
                  setTicked(new Set())
                  void query.refetch()
                  toast.add({
                    title: t('egress.proposal.saved'),
                    type: 'success',
                  })
                },
              })
            }}
          >
            {t('egress.proposal.save')}
          </Button>
        </div>
      ) : null}
    </div>
  )
}

// ref: bb67ddf1af54
