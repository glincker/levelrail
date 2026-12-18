import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { SkeletonLine, type Tone } from '@/components/kit'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import type { AttentionLevel } from '../../lib/attentionSummary'
import { causeCount } from '../../lib/dashboardHome'
import { unsnoozeNow } from '../shell/snoozeStore'
import { useNodeListOptional } from '../../queries/nodes'
import { RelativeTime } from '../kit/RelativeTime'
import { useDashboardAttention } from './useDashboardAttention'
import { NoticeRows } from './DashboardBanners'
import { UpdateChip } from './UpdateChip'
import { useDashboardNotices } from '../../hooks/useDashboardNotices'

const LEVEL_TONE: Record<AttentionLevel, Tone> = {
  ok: 'success',
  warning: 'warning',
  critical: 'danger',
}

// Names beyond this collapse into a "+N" chip so a big outage stays one line.
const OFFLINE_NAMES_SHOWN = 3

/** Names the first offline nodes with a "+N" chip for the rest; one node keeps its since time. */
function OfflineNodes({
  nodes,
}: {
  nodes: Array<{ id: string; name: string; since?: string }>
}) {
  const { t } = useTranslation('dashboard')
  const first = nodes[0]
  if (!first) return null
  const since = nodes.find((n) => n.since)?.since
  const link = cn('hover:underline', TONE.danger.text)
  if (nodes.length === 1) {
    return (
      <Link
        to="/nodes/$id"
        params={{ id: first.id }}
        className={cn(
          'flex flex-wrap items-center gap-x-1.5 text-sm font-medium',
          link,
        )}
      >
        <ServerGlassIcon aria-hidden="true" className="size-5" />
        {t('strip.nodeOffline', { count: 1, names: first.name })}
        {since ? (
          <span className="font-normal">
            {t('strip.nodeOfflineSince')} <RelativeTime at={since} live />
          </span>
        ) : null}
      </Link>
    )
  }
  const shown = nodes.slice(0, OFFLINE_NAMES_SHOWN)
  const rest = nodes.length - shown.length
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1 text-sm">
      <ServerGlassIcon
        aria-hidden="true"
        className={cn('size-5', TONE.danger.text)}
      />
      <span className={cn('font-medium', TONE.danger.text)}>
        {t('strip.nodeOfflineCount', { count: nodes.length })}
      </span>
      {shown.map((n) => (
        <Link
          key={n.id}
          to="/nodes/$id"
          params={{ id: n.id }}
          className={cn('max-w-40 truncate', link)}
        >
          {n.name}
        </Link>
      ))}
      {rest > 0 ? (
        <Link
          to="/nodes"
          aria-label={t('strip.nodeOfflineMoreLabel', { count: rest })}
          className={cn(
            'rounded-full border px-2 py-0.5 text-xs font-medium hover:underline',
            TONE.danger.soft,
            TONE.danger.border,
            TONE.danger.text,
          )}
        >
          {t('strip.nodeOfflineMore', { count: rest })}
        </Link>
      ) : null}
    </span>
  )
}

/** StatusStrip is the one place the dashboard states fleet health and platform notices, collapsed to a single line. */
export function StatusStrip({
  apps,
  trailing,
  chips,
}: {
  apps?: number
  trailing?: ReactNode
  // Extra attention items that share the one rail, such as the recovery gaps.
  chips?: ReactNode
}) {
  const { t } = useTranslation('dashboard')
  const { level, count, visible, snoozed, isLoading, incomplete } =
    useDashboardAttention()
  const notices = useDashboardNotices()
  const nodeList = useNodeListOptional()
  const offlineNodes = (nodeList.data ?? [])
    .filter((n) => n.status === 'offline')
    .map((n) => ({
      id: n.id,
      name: n.name,
      since: n.offline_since ?? n.last_seen_at,
    }))
  const nodesDown = offlineNodes.length > 0
  const [open, setOpen] = useState(false)
  const worst: Tone = nodesDown
    ? 'danger'
    : notices.some((n) => n.tone === 'danger')
      ? 'danger'
      : LEVEL_TONE[level]
  // With a source missing, an empty list proves nothing, so it never reads as all good.
  const unchecked = level === 'ok' && incomplete
  const tone =
    !nodesDown && level === 'ok' && (unchecked || notices.length > 0)
      ? 'warning'
      : worst
  const causes = causeCount(visible)
  const Icon = tone === 'success' ? CircleCheckGlassIcon : CircleAlertGlassIcon
  const label = unchecked
    ? t('strip.unchecked')
    : level === 'ok'
      ? t('strip.ok', { count: apps ?? 0 })
      : causes < count
        ? t('strip.causes', { count, causes })
        : t('strip.issues', { count })
  return (
    <div className="flex flex-col gap-2">
      <div className={cn('rounded-xl px-4 py-1.5', TONE[tone].soft)}>
        <div
          role="status"
          className="flex flex-wrap items-center gap-x-3 gap-y-2"
        >
          {nodesDown ? (
            <OfflineNodes nodes={offlineNodes} />
          ) : isLoading ||
            (apps === undefined && level === 'ok' && !unchecked) ? (
            <SkeletonLine width={220} className="h-5" />
          ) : (
            <span
              className={cn(
                'flex items-center gap-2 text-sm font-medium',
                TONE[tone].text,
              )}
            >
              <Icon aria-hidden="true" className="size-5" />
              {label}
            </span>
          )}
          <span className="ml-auto flex flex-wrap items-center gap-2">
            <UpdateChip />
            {chips}
            {notices.length > 0 ? (
              <button
                type="button"
                aria-expanded={open}
                onClick={() => {
                  setOpen((v) => !v)
                }}
                className="inline-flex items-center gap-1 rounded-full border border-border px-2.5 py-1 text-xs text-foreground transition-colors hover:bg-muted"
              >
                {t('strip.warnings', { count: notices.length })}
                <ChevronDownGlassIcon
                  aria-hidden="true"
                  className={cn(
                    'size-4.5 transition-transform',
                    open && 'rotate-180',
                  )}
                />
              </button>
            ) : null}
            {snoozed.length > 0 ? (
              <button
                type="button"
                onClick={() => {
                  snoozed.forEach((i) => {
                    unsnoozeNow(i.id)
                  })
                }}
                className="text-xs text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
              >
                {t('strip.showSnoozed', { count: snoozed.length })}
              </button>
            ) : null}
            {level === 'ok' ? null : (
              <Link
                to="/status"
                className="text-xs text-muted-foreground hover:text-foreground"
              >
                {t('strip.details')}
              </Link>
            )}
            {trailing}
          </span>
        </div>
        {open && notices.length > 0 ? (
          <div className="mt-2 border-t border-border pt-2">
            <NoticeRows notices={notices} />
          </div>
        ) : null}
      </div>
    </div>
  )
}
