import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { EngineMark } from '@/components/EngineMark'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useBackupReadiness } from '../../queries/backupReadiness'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import { useControlPlaneDr } from '../../queries/controlPlaneDr'
import { useDatabases } from '../../queries/databases'
import { useRehydrateReport } from '../../queries/rehydrate'
import { useResilienceReport } from '../../queries/resilience'
import { userListQueryOptions } from '../../queries/users'
import type { ReadinessResource } from '../../types/backupReadiness'
import { ProtectPlanDialog } from '../backups/ProtectPlanDialog'
import { FLOATING_CARD } from './cardStyle'
import {
  deriveRecovery,
  groupGaps,
  type RecoveryGap,
  type RecoveryRow,
  type RecoverySource,
  type RecoveryState,
} from './recoveryVerdict'

const SHOWN_ROWS = 3
const SHOWN_NAMES = 3

const STATE_BADGE = {
  ready: 'success',
  gaps: 'warning',
  not_setup: 'destructive',
  unknown: 'muted',
} as const satisfies Record<RecoveryState, string>

const ACTION_CLASS = cn(
  buttonVariants({ size: 'sm', variant: 'outline' }),
  'ml-auto',
)

const DR_CODES = [
  'not_configured',
  'disabled',
  'never_backed_up',
  'master_key_missing',
  'no_destination',
  'no_recipients',
  'escrow_same_bucket',
  'escrow_stale',
  'copy_behind',
  'backup_failed',
  'backup_overdue',
  'escrow_missing',
  'escrow_unacknowledged',
  'no_drill',
  'drill_failed',
  'drill_partial',
  'drill_overdue',
] as const

function ResourceAction({
  gap,
  noTarget,
  onFix,
}: {
  gap: Extract<RecoveryGap, { kind: 'resource' }>
  noTarget: boolean
  onFix: () => void
}) {
  const { t } = useTranslation('recovery')
  const { resource, fix } = gap
  // Without a target the plan dialog can create nothing, so go add one.
  if (fix === 'fix' && noTarget) {
    return (
      <Link to="/settings/backup-targets" className={ACTION_CLASS}>
        {t('action.addTarget')}
      </Link>
    )
  }
  if (fix === 'fix') {
    return (
      <Button size="sm" variant="outline" className="ml-auto" onClick={onFix}>
        {t('action.fix')}
      </Button>
    )
  }
  if (fix === 'offBox') {
    return (
      <Link to="/settings/backup-targets" className={ACTION_CLASS}>
        {t('action.offBox')}
      </Link>
    )
  }
  if (fix === 'key') {
    return (
      <Link to="/security" className={ACTION_CLASS}>
        {t('action.key')}
      </Link>
    )
  }
  return resource.kind === 'database' ? (
    <Link
      to="/databases/$name/overview"
      params={{ name: resource.name }}
      className={ACTION_CLASS}
    >
      {t('action.open')}
    </Link>
  ) : (
    <Link
      to="/apps/$name/volumes"
      params={{ name: resource.app_name ?? '' }}
      className={ACTION_CLASS}
    >
      {t('action.open')}
    </Link>
  )
}

function resourceName(r: ReadinessResource) {
  return r.kind === 'volume' ? `${r.app_name ?? ''}/${r.name}` : r.name
}

function GapRow({
  row,
  engines,
  noTarget,
  onFix,
}: {
  row: RecoveryRow
  engines: Map<string, string>
  noTarget: boolean
  onFix: () => void
}) {
  const { t } = useTranslation(['recovery', 'backups', 'resilience'])
  const [gap] = row
  const names: string[] = []
  const logos = new Set<string>()
  for (const g of row) {
    if (g.kind !== 'resource') continue
    names.push(resourceName(g.resource))
    const engine =
      g.resource.kind === 'database' ? engines.get(g.resource.name) : undefined
    if (engine) logos.add(engine)
  }
  let name = t('dr.label')
  let detail: string
  let action: React.ReactNode
  if (gap.kind === 'resource') {
    name = names.slice(0, SHOWN_NAMES).join(', ')
    if (names.length > SHOWN_NAMES)
      name = `${name} ${t('extra', { count: names.length - SHOWN_NAMES })}`
    detail = gap.reason
      ? t(`backups:readiness.reason.${gap.reason.code}`, {
          defaultValue: gap.reason.text,
        })
      : t('backups:readiness.verdict.unknown')
    action = <ResourceAction gap={gap} noTarget={noTarget} onFix={onFix} />
  } else if (gap.kind === 'dr') {
    const code = DR_CODES.find((c) => c === gap.code)
    detail = code ? t(`dr.${code}`) : gap.text
    if (row.length > 1)
      detail = `${detail} ${t('extra', { count: row.length - 1 })}`
    action = (
      <Link to="/settings/control-plane-backup" className={ACTION_CLASS}>
        {t('action.setUp')}
      </Link>
    )
  } else if (gap.kind === 'resilience') {
    name = t(`resilience:scenario.${gap.scenario}`, {
      defaultValue: gap.scenario,
    })
    detail = t('resilience')
    action = (
      <Link to="/settings/system-status" className={ACTION_CLASS}>
        {t('action.review')}
      </Link>
    )
  } else {
    detail = t('rehydrate', { failed: gap.failed, blocked: gap.blocked })
    action = (
      <Link to="/settings/dr-report" className={ACTION_CLASS}>
        {t('action.review')}
      </Link>
    )
  }
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
      {[...logos].map((engine) => (
        <EngineMark key={engine} engine={engine} className="size-5" />
      ))}
      <span className="min-w-0 truncate text-sm font-medium">{name}</span>
      <span className="min-w-0 text-xs text-muted-foreground">{detail}</span>
      {action}
    </li>
  )
}

/** Home verdict over backup readiness, control plane DR and drill results. */
export default function RecoveryCard() {
  const { t } = useTranslation('recovery')
  const isRoot = useIsRoot()
  const users = useQuery(userListQueryOptions())
  const readiness = useBackupReadiness()
  const dr = useControlPlaneDr()
  const resilience = useResilienceReport()
  // The server recovery report is root only.
  const rehydrate = useRehydrateReport(isRoot)
  const databases = useDatabases()
  const targets = useBackupTargetsOptional()
  const [fixing, setFixing] = useState(false)
  const [expanded, setExpanded] = useState(false)

  const pending =
    users.isPending ||
    readiness.isPending ||
    dr.isPending ||
    resilience.isPending ||
    (isRoot && rehydrate.isPending)
  if (pending) {
    return (
      <div aria-busy="true" aria-label={t('loading')}>
        <Skeleton className="h-16 w-full" />
      </div>
    )
  }

  // A failed refetch keeps old data on screen, so it is dropped here.
  const unchecked: RecoverySource[] = []
  if (users.isError) unchecked.push('access')
  if (readiness.isError) unchecked.push('readiness')
  if (dr.isError) unchecked.push('dr')
  if (resilience.isError) unchecked.push('resilience')
  if (isRoot && rehydrate.isError) unchecked.push('rehydrate')

  const verdict = deriveRecovery({
    readiness: readiness.isError ? undefined : readiness.data,
    dr: dr.isError ? undefined : dr.data,
    resilience: resilience.isError ? undefined : resilience.data,
    rehydrate: isRoot && !rehydrate.isError ? rehydrate.data : null,
    unchecked,
  })
  const { state, gaps } = verdict
  const total = readiness.data?.summary.total ?? 0
  const rows = groupGaps(gaps)
  const hidden = rows
    .slice(SHOWN_ROWS)
    .reduce((count, row) => count + row.length, 0)
  const engines = new Map(databases.data?.map((d) => [d.name, d.engine]))

  let summary: string
  if (state === 'ready') summary = t('summary.ready', { count: total })
  else if (state === 'not_setup') summary = t('summary.not_setup')
  else if (state === 'gaps') summary = t('summary.gaps', { count: gaps.length })
  else if (verdict.unchecked.length === 0 && total === 0)
    summary = t('summary.empty')
  else summary = t('summary.unchecked')

  return (
    <section
      aria-labelledby="recovery-title"
      className={cn(FLOATING_CARD, 'space-y-1 p-4')}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <ShieldCheckGlassIcon aria-hidden="true" className="size-5" />
        <h2 id="recovery-title" className="text-sm font-semibold">
          {t('title')}
        </h2>
        <Badge variant={STATE_BADGE[state]}>{t(`state.${state}`)}</Badge>
        <p className="text-xs text-muted-foreground">{summary}</p>
        <Link
          to="/backups"
          className="ml-auto text-xs text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
        >
          {t('details')}
        </Link>
      </div>
      {rows.length > 0 ? (
        <ul className="divide-y divide-border">
          {rows.slice(0, expanded ? rows.length : SHOWN_ROWS).map((row, i) => (
            <GapRow
              key={i}
              row={row}
              engines={engines}
              noTarget={targets.data?.length === 0}
              onFix={() => {
                setFixing(true)
              }}
            />
          ))}
        </ul>
      ) : null}
      {hidden > 0 ? (
        <Button
          size="sm"
          variant="ghost"
          aria-expanded={expanded}
          onClick={() => {
            setExpanded((v) => !v)
          }}
        >
          {expanded ? t('less') : t('more', { count: hidden })}
        </Button>
      ) : null}
      {verdict.unchecked.length > 0 ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('unchecked', {
            sources: verdict.unchecked.map((s) => t(`source.${s}`)).join(', '),
          })}
        </p>
      ) : null}
      {fixing ? (
        <ProtectPlanDialog
          onClose={() => {
            setFixing(false)
          }}
        />
      ) : null}
    </section>
  )
}

// ref: ec2880910ada
