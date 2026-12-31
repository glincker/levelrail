import { TruncatedText } from '@/components/ui/TruncatedText'
import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { copyText } from '@/lib/clipboard'
import { Link } from '@tanstack/react-router'
import { useVirtualizer } from '@tanstack/react-virtual'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { RelativeTime, StatusPill } from '@/components/kit'
import { DurationBar } from '@/components/kit/DurationBar'
import { AppLogo } from '../apps/AppMetaChips'
import { useAbilities } from '../../hooks/useAbilities'
import { deployLogsPath } from '../../queries/deployments'
import { ImageBloatNote } from './ImageBloatNote'
import { BuildWhy } from './BuildWhy'
import { useBuildAction, type BuildRow } from '../../queries/buildCenter'
import { useBuildQueue } from '../../queries/buildQueue'
import {
  cacheLabel,
  deltaLabel,
  durationLabel,
  isStuck,
  isWaiting,
  sizeLabel,
  statusTone,
} from './buildFormat'

const VIRTUALIZE_ABOVE = 50
const ROW_HEIGHT_PX = 76
const COLS =
  '@3xl:grid-cols-[minmax(0,2fr)_minmax(0,1.1fr)_5rem_4rem_minmax(0,1.1fr)_minmax(0,1fr)_minmax(0,1.6fr)] items-start gap-x-3 px-4 @3xl:items-center'
// Narrow containers stack each row: name and status, then metrics, then actions.
const ROW = `grid grid-cols-[repeat(3,minmax(0,1fr))_auto] gap-y-2 py-3 @3xl:h-[76px] @3xl:py-0 ${COLS}`
const NARROW_LABEL = 'block text-xs text-muted-foreground @3xl:hidden'

interface RowProps {
  row: BuildRow
  running: number
  nowMs: number
  maxSeconds: number
  onFixCache: () => void
  waitReason?: string
}

function BuildRowItem({
  row,
  waitReason,
  running,
  nowMs,
  maxSeconds,
  onFixCache,
}: RowProps) {
  const { t } = useTranslation('buildCenter')
  const cancel = useBuildAction('cancel')
  const retry = useBuildAction('retry')
  const canDeploy = useAbilities().can('deploy')
  const stuck = isStuck(row, running, nowMs)
  const delta = deltaLabel(row.image_delta_bytes)
  const status = isWaiting(row)
    ? t('status.queuedAt', { position: row.queue_position })
    : t(`status.${row.status}`, { defaultValue: row.status })

  const act = (kind: 'cancel' | 'retry') => {
    const m = kind === 'cancel' ? cancel : retry
    m.mutate(row, {
      onSuccess: () => {
        toast.add({ title: t(`actions.${kind}Done`), type: 'success' })
      },
      onError: (e) => {
        toast.add({
          title: t(`actions.${kind}Failed`),
          description: e.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <div
      className={`${ROW} border-b border-border text-sm`}
      data-testid={`build-row-${row.id}`}
    >
      <span className="col-span-3 flex min-w-0 items-center gap-2 @3xl:col-span-1">
        <AppLogo image={row.image ?? ''} />
        <span className="min-w-0">
          <Link
            to="/apps/$name"
            params={{ name: row.app }}
            className="block min-w-0 underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          >
            <TruncatedText text={row.app} className="truncate font-medium" />
          </Link>
          <span className="flex min-w-0 items-center gap-1">
            <TruncatedText
              text={`${row.commit_sha ? row.commit_sha.slice(0, 8) : row.id}${row.branch ? ` ${row.branch}` : ''}`}
              className="font-mono text-xs text-muted-foreground"
            />
            {row.commit_sha ? (
              <Button
                size="icon-xs"
                variant="ghost"
                aria-label={t('commit.copy', {
                  sha: row.commit_sha.slice(0, 8),
                })}
                onClick={() => {
                  void copyText(row.commit_sha ?? '', undefined, {
                    title: t('commit.copied'),
                  })
                }}
              >
                <CopyGlassIcon className="size-4" aria-hidden="true" />
              </Button>
            ) : null}
          </span>
        </span>
      </span>
      <span className="flex min-w-0 flex-col items-end gap-1 @3xl:items-start">
        <StatusPill
          tone={stuck ? 'warning' : statusTone(row.status)}
          label={stuck ? t('status.stuck') : status}
          live={row.status === 'running' && !stuck}
          size="sm"
        />
        {waitReason ? (
          <TruncatedText
            text={waitReason}
            className="max-w-full text-xs text-muted-foreground"
          />
        ) : (
          <span className="text-xs text-muted-foreground">
            <RelativeTime at={row.started_at} />
          </span>
        )}
      </span>
      <span className="flex flex-col gap-1 tabular-nums">
        <span className={NARROW_LABEL}>{t('columns.duration')}</span>
        {durationLabel(row.duration_seconds)}
        {row.duration_seconds === undefined ? null : (
          <DurationBar value={row.duration_seconds} max={maxSeconds} />
        )}
      </span>
      <span className="tabular-nums">
        <span className={NARROW_LABEL}>{t('columns.cache')}</span>
        {cacheLabel(row.cache_hit_ratio)}
      </span>
      <span className="min-w-0">
        <span className={NARROW_LABEL}>{t('columns.image')}</span>
        <span className="block tabular-nums">{sizeLabel(row.image_bytes)}</span>
        {delta ? (
          <span className="block text-xs text-muted-foreground tabular-nums">
            {delta}
          </span>
        ) : null}
        <ImageBloatNote bloat={row.image_bloat} />
      </span>
      <span className="max-w-32 min-w-0 text-muted-foreground @3xl:max-w-none">
        <span className={NARROW_LABEL}>{t('columns.node')}</span>
        <TruncatedText text={row.node || t('node.local')} />
        <TruncatedText text={row.platform ?? '-'} className="text-xs" />
      </span>
      <span className="col-span-4 flex min-w-0 flex-col items-end gap-1 @3xl:col-span-1">
        <BuildWhy row={row} />
        <span className="flex flex-wrap justify-end gap-1.5">
          <Button
            variant="ghost"
            size="sm"
            nativeButton={false}
            render={<Link {...deployLogsPath(row)} />}
          >
            {t('actions.logs')}
          </Button>
          {canDeploy && row.can_cancel ? (
            <Button
              variant={stuck ? 'default' : 'outline'}
              size="sm"
              disabled={cancel.isPending}
              onClick={() => {
                act('cancel')
              }}
            >
              {stuck ? t('actions.cancelStuck') : t('actions.cancel')}
            </Button>
          ) : null}
          {canDeploy && row.can_retry ? (
            <Button
              variant="outline"
              size="sm"
              disabled={retry.isPending}
              onClick={() => {
                act('retry')
              }}
            >
              {t('actions.retry')}
            </Button>
          ) : null}
          {row.hint?.fix === 'prune_cache' ? (
            <Button size="sm" onClick={onFixCache}>
              {t('actions.freeCache')}
            </Button>
          ) : null}
        </span>
      </span>
    </div>
  )
}

interface TableProps {
  rows: BuildRow[]
  running: number
  onFixCache: () => void
}

export function BuildsTable({ rows, running, onFixCache }: TableProps) {
  const { t } = useTranslation('buildCenter')
  const parentRef = useRef<HTMLDivElement>(null)
  const virtualize = rows.length > VIRTUALIZE_ABOVE
  const queue = useBuildQueue().data
  const waitReasons = new Map(
    (queue?.queued ?? []).map((q) => [q.deploy_id, q.wait_reason]),
  )
  const nowMs = Date.now()
  const maxSeconds = rows.reduce(
    (m, r) => Math.max(m, r.duration_seconds ?? 0),
    0,
  )
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => ROW_HEIGHT_PX,
    overscan: 8,
  })

  return (
    <div
      ref={parentRef}
      className={`@container overflow-auto rounded-lg border border-border bg-card ${virtualize ? 'h-[60vh]' : ''}`}
    >
      <div
        className={`${COLS} sticky top-0 z-10 hidden border-b border-border bg-card py-2 text-xs font-medium text-muted-foreground @3xl:grid`}
      >
        <span>{t('columns.build')}</span>
        <span>{t('columns.status')}</span>
        <span>{t('columns.duration')}</span>
        <span>{t('columns.cache')}</span>
        <span>{t('columns.image')}</span>
        <span>{t('columns.node')}</span>
        <span className="text-right">{t('columns.actions')}</span>
      </div>
      {virtualize ? (
        <div
          className="relative"
          style={{ height: virtualizer.getTotalSize() }}
        >
          {virtualizer.getVirtualItems().map((v) => {
            const row = rows[v.index]
            if (!row) return null
            return (
              <div
                key={row.id}
                ref={virtualizer.measureElement}
                data-index={v.index}
                className="absolute top-0 left-0 w-full"
                style={{ transform: `translateY(${v.start}px)` }}
              >
                <BuildRowItem
                  row={row}
                  waitReason={waitReasons.get(row.id)}
                  running={running}
                  nowMs={nowMs}
                  maxSeconds={maxSeconds}
                  onFixCache={onFixCache}
                />
              </div>
            )
          })}
        </div>
      ) : (
        rows.map((row) => (
          <BuildRowItem
            key={row.id}
            row={row}
            waitReason={waitReasons.get(row.id)}
            running={running}
            nowMs={nowMs}
            maxSeconds={maxSeconds}
            onFixCache={onFixCache}
          />
        ))
      )}
    </div>
  )
}
