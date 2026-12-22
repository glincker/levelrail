import { Link } from '@tanstack/react-router'
import { ShieldAlertGlassIcon, ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { TONE } from '@/components/kit/tone'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { cn } from '@/lib/utils'
import type { ZoneRisk } from './zoneModel'

const CHIP = cn(
  'inline-flex min-h-8 items-center gap-2 rounded-full border px-3 text-sm',
  'hover:underline focus-visible:ring-2 focus-visible:ring-ring',
  TONE.warning.border,
  TONE.warning.soft,
)

const ACTION: Record<string, string> = {
  noBackups: 'setUpBackups',
  backupFailing: 'fixBackups',
  disk: 'freeSpace',
  volumeNoBackups: 'setUpBackups',
  volumeBackupFailing: 'fixBackups',
  deployFailed: 'seeDeploy',
}

// Every chip leads to the existing page that fixes it.
export function RiskChip({
  risk,
  className,
}: {
  risk: ZoneRisk
  className?: string
}) {
  const t = useUntypedNamespaceT('canvas')
  const chip = cn(CHIP, className)
  const body = (
    <>
      <span>
        {t(`zones.risk.${risk.id}`, {
          name: risk.name,
          percent: risk.percent,
          replicas: risk.replicas,
        })}
      </span>
      <span className="font-semibold">
        {t(`zones.action.${ACTION[risk.id] ?? 'open'}`)}
      </span>
    </>
  )
  const params = { name: risk.name }
  if (risk.id === 'volumeNoBackups' || risk.id === 'volumeBackupFailing')
    return (
      <Link to="/backups" className={chip}>
        {body}
      </Link>
    )
  if (risk.id === 'domain')
    return (
      <Link to="/domains" className={chip}>
        {body}
      </Link>
    )
  if (risk.workload === 'database')
    return (
      <Link
        to="/databases/$name/overview"
        params={params}
        hash={ACTION[risk.id] ? 'backups' : undefined}
        className={chip}
      >
        {body}
      </Link>
    )
  if (risk.id === 'disk' && risk.local)
    return (
      <Link to="/settings/cleanup" search={{ tab: 'disk' }} className={chip}>
        {body}
      </Link>
    )
  if (risk.serverId)
    return (
      <Link to="/nodes/$id" params={{ id: risk.serverId }} className={chip}>
        {body}
      </Link>
    )
  // The control plane has no node page until it has a node row.
  if (['server', 'disk', 'memory', 'cpu'].includes(risk.id))
    return (
      <Link to="/nodes" className={chip}>
        {body}
      </Link>
    )
  return (
    <Link to="/apps/$name" params={params} className={chip}>
      {body}
    </Link>
  )
}

// One plain sentence on whether the fleet is fine, then what is not.
export function ZoneHeadline({
  stats,
  risks,
}: {
  stats: { id: string; value: number }[]
  risks: ZoneRisk[]
}) {
  const t = useUntypedNamespaceT('canvas')
  const ok = risks.length === 0
  const Icon = ok ? ShieldCheckGlassIcon : ShieldAlertGlassIcon
  return (
    <div className="glass glass-regular flex min-h-14 flex-wrap items-center gap-x-4 gap-y-2 rounded-2xl px-4 py-2">
      <div role="status" className="flex items-center gap-3">
        <Icon
          className={cn(
            'size-6 shrink-0',
            ok ? TONE.success.text : TONE.warning.text,
          )}
          aria-hidden="true"
        />
        <p className="text-base font-semibold">
          {ok
            ? t('zones.headline.ok')
            : t('zones.headline.attention', { total: risks.length })}
        </p>
      </div>
      {ok ? null : (
        <ul
          aria-label={t('zones.headline.risks')}
          className="order-last flex basis-full flex-wrap gap-2"
        >
          {risks.map((r) => (
            <li key={r.key}>
              <RiskChip risk={r} />
            </li>
          ))}
        </ul>
      )}
      <dl className="ml-auto flex flex-wrap gap-x-4 gap-y-1 max-sm:hidden">
        {stats.map((s) => (
          <div
            key={s.id}
            className="flex flex-row-reverse items-baseline gap-1"
          >
            <dt className="text-xs text-muted-foreground">
              {t(`zones.stats.${s.id}`)}
            </dt>
            <dd className="text-base font-semibold tabular-nums">{s.value}</dd>
          </div>
        ))}
      </dl>
    </div>
  )
}

// ref: 8ea28636ccbd
