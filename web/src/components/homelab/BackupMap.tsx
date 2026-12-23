import { Suspense, lazy, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArchiveGlassIcon,
  ArrowDownGlassIcon,
  DatabaseGlassIcon,
  FolderGlassIcon,
  ServerGlassIcon,
  ShieldOffGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type {
  BackupCoverage,
  CoverageRow,
  CoverageState,
} from '../../types/backupCoverage'
import { rowKey, rowLabel } from '../backups/coverageHelpers'
import { RelativeTime } from '../kit/RelativeTime'
import { StatusShape } from '../kit/StatusShape'
import { TONE, type StatusState } from '../kit/tone'
import { LEVEL_TONE } from '../nas/nasModel'
import {
  ISSUE_LEVEL,
  soundTargetsFirst,
  type Lane,
  type LaneIssue,
} from './backupLanes'
import { fixClass, SQUARE } from './ProblemLines'

const ProtectAllDialog = lazy(() =>
  import('../backups/ProtectAllDialog').then((m) => ({
    default: m.ProtectAllDialog,
  })),
)

const ROW_STATE: Record<CoverageState, StatusState> = {
  verified: 'healthy',
  unverified: 'scheduled',
  never_ran: 'degraded',
  failing: 'failed',
  unprotected: 'degraded',
}

// A lane stays a glance; the full list lives on the Backups page.
const SHOWN = 6

const ISSUE_LINK: Partial<
  Record<LaneIssue, '/backups' | '/settings/backup-targets'>
> = {
  failing: '/backups',
  neverRan: '/backups',
  failingNas: '/settings/backup-targets',
  sameDisk: '/settings/backup-targets',
}

function Source({ row }: Readonly<{ row: CoverageRow }>) {
  const { t } = useTranslation('homelab')
  const Icon = row.kind === 'database' ? DatabaseGlassIcon : FolderGlassIcon
  return (
    <li className="flex min-w-0 items-center gap-1.5 rounded-md bg-(--glinr-surface-sunken) px-2 py-1 text-xs ring-1 ring-border">
      <Icon
        aria-hidden="true"
        className="size-4 shrink-0 text-muted-foreground"
      />
      <span className="min-w-0 wrap-anywhere">{rowLabel(row)}</span>
      <StatusShape state={ROW_STATE[row.state]} className="size-2" />
      <span className="sr-only">{t(`map.state.${row.state}`)}</span>
    </li>
  )
}

function LaneRow({
  lane,
  onProtect,
}: Readonly<{ lane: Lane; onProtect: () => void }>) {
  const { t } = useTranslation('homelab')
  const nowhere = lane.issue === 'unprotected'
  const level = lane.issue ? ISSUE_LEVEL[lane.issue] : 'ok'
  const more = lane.rows.length - SHOWN
  const link = lane.issue ? ISSUE_LINK[lane.issue] : undefined
  const Icon = nowhere
    ? ShieldOffGlassIcon
    : lane.provider === 'local'
      ? ServerGlassIcon
      : ArchiveGlassIcon
  const name = lane.name ?? t('map.nowhere')
  return (
    <li className="grid items-center gap-x-3 gap-y-1.5 py-3 first:pt-0 last:pb-0 lg:grid-cols-2 lg:gap-x-8">
      {lane.rows.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('map.issue.unused')}</p>
      ) : (
        <ul aria-label={t('map.sources')} className="flex flex-wrap gap-1.5">
          {lane.rows.slice(0, SHOWN).map((r) => (
            <Source key={rowKey(r)} row={r} />
          ))}
          {more > 0 ? (
            <li className="flex items-center px-1 text-xs">
              <Link
                to="/backups"
                className="rounded-sm underline underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                {t('map.more', { count: more })}
              </Link>
            </li>
          ) : null}
        </ul>
      )}
      <ArrowDownGlassIcon
        aria-hidden="true"
        className="ml-2 size-4 text-muted-foreground lg:hidden"
      />
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
        <span
          aria-hidden="true"
          className={cn(
            'grid size-9 shrink-0 place-items-center rounded-lg ring-1',
            nowhere
              ? 'border border-dashed border-border text-muted-foreground ring-transparent'
              : 'bg-(--glinr-surface-sunken) ring-border',
          )}
        >
          <Icon className="size-5" />
        </span>
        <div className="min-w-0 flex-1 basis-40">
          <h3 className="text-sm font-medium wrap-anywhere">{name}</h3>
          <p className="text-xs wrap-anywhere text-muted-foreground">
            {lane.host ? (
              <>
                <Link
                  to="/storage/nas"
                  search={{ host: lane.host }}
                  className="rounded-sm underline underline-offset-4 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {lane.host}
                </Link>
                {lane.place ? ` · ${lane.place}` : ''}
              </>
            ) : (
              lane.place
            )}
            {lane.lastAt ? (
              <>
                {lane.host || lane.place ? ' · ' : ''}
                {t('map.last')} <RelativeTime at={lane.lastAt} />
              </>
            ) : null}
          </p>
          {lane.issue && lane.issue !== 'unused' ? (
            <p className={cn('text-xs', TONE[LEVEL_TONE[level]].text)}>
              {t(`map.issue.${lane.issue}`)}
            </p>
          ) : null}
        </div>
        {nowhere ? (
          <Button
            size="sm"
            variant="outline"
            className={fixClass('warning')}
            onClick={onProtect}
          >
            {t('map.protect', { count: lane.rows.length })}
          </Button>
        ) : link && lane.issue ? (
          <Link
            to={link}
            aria-label={`${t(`map.fix.${lane.issue}`)}: ${name}`}
            className={fixClass(level === 'critical' ? 'critical' : 'warning')}
          >
            {t(`map.fix.${lane.issue}`)}
          </Link>
        ) : null}
      </div>
    </li>
  )
}

/** What is copied where: data on the left, its destination on the right. */
export function BackupMap({
  title,
  lanes,
  coverage,
  failed,
  totals = false,
}: Readonly<{
  title: string
  lanes: Lane[]
  coverage?: BackupCoverage
  failed: boolean
  /** Fleet-wide protected count, only where every lane is shown. */
  totals?: boolean
}>) {
  const { t } = useTranslation('homelab')
  const [open, setOpen] = useState(false)
  const [seen, setSeen] = useState(false)
  const summary = totals ? coverage?.summary : undefined
  return (
    <section
      id="homelab-backups"
      aria-labelledby="homelab-backups-title"
      className="glinr-surface flex flex-col gap-3 p-(--glinr-card-pad)"
    >
      <header className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h2 id="homelab-backups-title" className="glinr-panel-header">
          {title}
        </h2>
        {summary && summary.total > 0 ? (
          <p className="text-sm text-muted-foreground tabular-nums">
            {t('map.protected', {
              protected: summary.protected,
              total: summary.total,
            })}
          </p>
        ) : null}
      </header>
      {!coverage ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t(failed ? 'notLoaded' : 'checking')}
        </p>
      ) : lanes.length === 0 ? (
        <div className="flex flex-wrap items-center gap-3">
          <p className="text-sm text-muted-foreground">{t('map.empty')}</p>
          <Link
            to="/settings/backup-targets"
            className={cn(
              buttonVariants({ size: 'sm', variant: 'outline' }),
              SQUARE,
            )}
          >
            {t('add.target')}
          </Link>
        </div>
      ) : (
        <ul className="divide-y divide-border">
          {lanes.map((lane) => (
            <LaneRow
              key={lane.id}
              lane={lane}
              onProtect={() => {
                setSeen(true)
                setOpen(true)
              }}
            />
          ))}
        </ul>
      )}
      {coverage && seen ? (
        <Suspense fallback={null}>
          <ProtectAllDialog
            open={open}
            onOpenChange={setOpen}
            targets={soundTargetsFirst(coverage.targets, lanes)}
            defaults={coverage.defaults}
            scratchCount={coverage.summary.scratch}
          />
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: a5f38d125033
