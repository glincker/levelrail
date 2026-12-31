import { useEffect, useMemo, useRef, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CommitGraphGlassIcon,
  GitBranchGlassIcon,
  RefreshCwGlassIcon,
  UndoGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { RelativeTime, SkeletonLine } from '@/components/kit'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { AppLogo } from '../apps/AppMetaChips'
import { cn } from '@/lib/utils'
import type { Deployment } from '../../types/deployment'
import {
  durationMs,
  headline,
  isRollback,
  rowKind,
  shortSha,
  subtitle,
} from '../../lib/deploymentPresentation'
import { Author, EnvPill, RowThumb, StatusCell } from './DeploymentRow'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

export const VIRTUALIZE_AFTER = 50

export function DeploymentsSkeleton({ rows = 8 }: { rows?: number }) {
  const { t } = useTranslation('deploys')
  return (
    <Card
      role="status"
      aria-label={t('list.loading')}
      className="gap-0 divide-y divide-border py-0"
    >
      {Array.from({ length: rows }, (_, i) => (
        <div
          key={i}
          data-testid="deployment-skeleton-row"
          className="flex min-w-0 items-center gap-3 p-3"
        >
          <SkeletonLine width="38%" />
          <div className="ml-auto flex items-center gap-4">
            <SkeletonLine width={64} />
            <SkeletonLine width={80} className="hidden md:block" />
            <SkeletonLine width={56} className="hidden md:block" />
          </div>
        </div>
      ))}
    </Card>
  )
}

export interface DeploymentListProps {
  rows: Deployment[]
  now: number
  openId: string
  focusId: string
  onOpen: (id: string) => void
  // Opens the deploy details, where the note is edited.
  onNote?: (id: string) => void
  scrollRef: RefObject<HTMLDivElement | null>
}

function TitleCell({ d }: { d: Deployment }) {
  const kind = rowKind(d)
  const sub = subtitle(d)
  const Lead = isRollback(d)
    ? UndoGlassIcon
    : kind === 'redeploy'
      ? RefreshCwGlassIcon
      : null
  return (
    <span className="flex min-w-0 flex-col">
      <span className="flex min-w-0 items-center gap-1.5 text-sm font-medium">
        {Lead ? (
          <Lead
            className="size-3.5 shrink-0 text-muted-foreground"
            aria-hidden="true"
          />
        ) : null}
        <span className="truncate">
          <ClipReveal text={headline(d)} />
          {headline(d)}
        </span>
      </span>
      {sub ? (
        <span
          className={cn(
            'truncate text-xs',
            d.status === 'failed'
              ? 'text-tone-danger'
              : 'text-muted-foreground',
          )}
        >
          <ClipReveal text={sub} />
          {sub}
        </span>
      ) : null}
    </span>
  )
}

export function DeploymentList({
  rows,
  now,
  openId,
  focusId,
  onOpen,
  onNote,
  scrollRef,
}: DeploymentListProps) {
  const { t } = useTranslation('deploys')
  // Bars are relative to the longest deploy currently listed.
  const maxMs = rows.reduce((m, d) => Math.max(m, durationMs(d, now) ?? 0), 0)
  const columns = useMemo<ResponsiveColumn<Deployment>[]>(
    () => [
      {
        id: 'deploy',
        primary: true,
        header: t('table.deploy'),
        cell: (d) => <TitleCell d={d} />,
      },
      {
        id: 'status',
        header: t('table.status'),
        width: 'w-44',
        cell: (d) => <StatusCell d={d} now={now} maxMs={maxMs} />,
      },
      {
        id: 'app',
        header: t('table.app'),
        priority: 2,
        width: 'w-44',
        cell: (d) => (
          <span className="flex min-w-0 items-center gap-2">
            <AppLogo image={d.image} />
            <span className="truncate text-sm text-foreground">
              <ClipReveal text={d.app} />
              {d.app}
            </span>
          </span>
        ),
      },
      {
        id: 'env',
        hideInCard: true,
        header: t('table.environment'),
        priority: 3,
        width: 'w-28',
        cell: (d) => <EnvPill d={d} />,
      },
      {
        id: 'commit',
        hideInCard: true,
        header: t('table.commit'),
        priority: 3,
        width: 'w-28',
        cell: (d) =>
          !isRollback(d) && d.commit_sha ? (
            <span className="flex items-center gap-1 font-mono text-xs text-muted-foreground">
              <CommitGraphGlassIcon className="size-5" aria-hidden="true" />
              {d.commit_url ? (
                <a
                  href={d.commit_url}
                  target="_blank"
                  rel="noreferrer"
                  aria-label={`${t('table.commit')} ${shortSha(d.commit_sha)}`}
                  className="rounded-sm underline underline-offset-2 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60"
                >
                  {shortSha(d.commit_sha)}
                </a>
              ) : (
                shortSha(d.commit_sha)
              )}
            </span>
          ) : null,
      },
      {
        id: 'branch',
        hideInCard: true,
        header: t('table.branch'),
        priority: 3,
        width: 'w-32',
        cell: (d) =>
          !isRollback(d) && d.branch ? (
            <span className="flex items-center gap-1 font-mono text-xs text-muted-foreground">
              <GitBranchGlassIcon
                className="size-5 shrink-0"
                aria-hidden="true"
              />
              <TruncatedText as="span" text={d.branch} className="truncate" />
            </span>
          ) : null,
      },
      {
        id: 'started',
        header: t('table.started'),
        priority: 2,
        width: 'w-28',
        cell: (d) => (
          <span className="text-xs text-muted-foreground">
            <RelativeTime at={d.started_at} live />
          </span>
        ),
      },
      {
        id: 'by',
        header: t('table.by'),
        priority: 3,
        width: 'w-24',
        hideInCard: true,
        cell: (d) => (
          <span className="flex items-center gap-2">
            <RowThumb url={d.preview_image_url} app={d.app} />
            <Author name={d.author} />
          </span>
        ),
      },
      ...(onNote
        ? [
            {
              id: 'note',
              header: t('note.label'),
              width: 'w-28',
              cell: (d: Deployment) => (
                <Button
                  variant="ghost"
                  size="xs"
                  onClick={() => {
                    onNote(d.id)
                  }}
                >
                  {d.note ? t('note.edit') : t('note.add')}
                </Button>
              ),
            },
          ]
        : []),
    ],
    [t, now, maxMs, onNote],
  )
  // Columns with no value on any row are dropped so the headline gets the space.
  const visibleColumns = useMemo(() => {
    const filled: Record<string, boolean> = {
      env: rows.some((d) => Boolean(d.environment)),
      commit: rows.some((d) => !isRollback(d) && Boolean(d.commit_sha)),
      branch: rows.some((d) => !isRollback(d) && Boolean(d.branch)),
      by: rows.some((d) => Boolean(d.author) || d.preview_image_url !== null),
    }
    return columns.filter((c) => filled[c.id] !== false)
  }, [columns, rows])
  return (
    <Card className="gap-0 py-0">
      <ResponsiveTable
        flush
        rows={rows}
        columns={visibleColumns}
        getRowId={(d) => d.id}
        ariaLabel={t('table.label')}
        virtualizeOver={VIRTUALIZE_AFTER}
        scrollHeightClass="h-[70vh]"
        scrollRef={scrollRef}
        focusRowId={focusId}
        onRowClick={(d) => {
          onOpen(d.id)
        }}
        getRowProps={(d) => ({
          'data-kind': rowKind(d),
          'aria-current': d.id === openId ? 'true' : undefined,
          className: cn(
            d.id === openId &&
              'bg-state-selected hover:bg-state-selected [ul>&]:shadow-[inset_2px_0_0_var(--state-accent)] [&>td:first-child]:shadow-[inset_2px_0_0_var(--state-accent)] hover:[&>td:first-child]:shadow-[inset_2px_0_0_var(--state-accent)]',
            d.id === focusId && 'ring-2 ring-ring/60 ring-inset',
            (rowKind(d) === 'superseded' || d.status === 'canceled') &&
              'opacity-70',
          ),
        })}
      />
    </Card>
  )
}

export function LoadMore({
  hasNext,
  fetching,
  failed,
  auto = false,
  onLoad,
}: {
  auto?: boolean
  hasNext: boolean
  fetching: boolean
  failed: boolean
  onLoad: () => void
}) {
  const { t } = useTranslation('deploys')
  const ref = useRef<HTMLDivElement>(null)
  const latest = useRef(onLoad)
  useEffect(() => {
    latest.current = onLoad
  })
  const watch = auto && hasNext && !fetching && !failed
  useEffect(() => {
    const el = ref.current
    if (!watch || !el || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver((entries) => {
      if (!entries.some((e) => e.isIntersecting)) return
      io.disconnect()
      latest.current()
    })
    io.observe(el)
    return () => {
      io.disconnect()
    }
  }, [watch])
  if (!hasNext) return null
  return (
    <div ref={ref} className="flex flex-col items-center gap-1 pt-3">
      {failed && (
        <p className="text-xs text-tone-danger">{t('list.loadMoreFailed')}</p>
      )}
      <Button variant="outline" size="sm" disabled={fetching} onClick={onLoad}>
        {fetching
          ? t('list.loadingShort')
          : failed
            ? t('list.retry')
            : t('list.loadMore')}
      </Button>
    </div>
  )
}
