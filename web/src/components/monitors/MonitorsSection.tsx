import { EmptyState } from '@/components/ui/empty-state'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  PlusGlassIcon,
  TrashGlassIcon,
  InboxGlassIcon,
  RefreshCwGlassIcon,
  PauseGlassIcon,
  PencilGlassIcon,
  PlayGlassIcon,
  RestoreGlassIcon,
  CopyGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import {
  deriveMonitorState,
  latestByLocation,
  latestFailure,
  lastCheckAt,
  monitorTarget,
  uptimePercent,
  type MonitorState,
} from '@/lib/monitors'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import {
  useDeleteMonitor,
  useMonitorResults,
  useMonitors,
  useRotateMonitorToken,
  useUpdateMonitor,
} from '../../queries/monitors'
import { useNodeListOptional } from '../../queries/nodes'
import { CONTROL_PLANE } from './LocationPicker'
import type { Monitor } from '../../types/monitor'
import { MonitorAlertNotice } from './MonitorAlertNotice'
import { LoadError } from '../LoadError'
import { MonitorForm, PingPanel } from './MonitorForm'
import { MonitorHistoryModal } from './MonitorHistoryModal'
import { WatchAllDomains } from './WatchAllDomains'
import { ImportMonitors } from './ImportMonitors'
import { PauseAllMonitors } from './PauseAllMonitors'

const STATE_VARIANT: Record<
  MonitorState,
  'success' | 'destructive' | 'muted' | 'warning'
> = {
  up: 'success',
  suspect: 'warning',
  down: 'destructive',
  recovering: 'warning',
  degraded: 'warning',
  paused: 'muted',
  unknown: 'muted',
  app_stopped: 'muted',
  app_asleep: 'muted',
}

export function MonitorRow({
  monitor,
  onDelete,
  onRotate,
  onToggle,
  onEdit,
  onDuplicate,
  onHistory,
}: {
  monitor: Monitor
  onDelete: (m: Monitor) => void
  onRotate?: (m: Monitor) => void
  onToggle?: (m: Monitor) => void
  onEdit?: (m: Monitor) => void
  onDuplicate?: (m: Monitor) => void
  onHistory?: (m: Monitor) => void
}) {
  const { t } = useTranslation('monitors')
  const ref = useRef<HTMLLIElement>(null)
  const [seen, setSeen] = useState(typeof IntersectionObserver === 'undefined')
  // Fetch results once the row scrolls into view, not for every row at mount.
  useEffect(() => {
    const el = ref.current
    if (seen || !el) return
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) setSeen(true)
    })
    io.observe(el)
    return () => {
      io.disconnect()
    }
  }, [seen])
  const { data } = useMonitorResults(monitor.id, seen)
  const state = deriveMonitorState(monitor, data)
  const last = lastCheckAt(data)
  const lastIso = last === undefined ? undefined : new Date(last).toISOString()
  const uptime = uptimePercent(data)
  const byLocation = latestByLocation(data)
  const quiet = ['up', 'paused', 'app_stopped', 'app_asleep'].includes(state)
  const failure = quiet ? undefined : latestFailure(data)
  const cause = [
    failure?.code ? t('cause.code', { code: failure.code }) : '',
    failure?.reason ?? '',
  ]
    .filter(Boolean)
    .join(', ')
  const { data: nodes } = useNodeListOptional()
  const locationName = (id: string) => {
    if (id === CONTROL_PLANE) return t('form.controlPlane')
    const list = Array.isArray(nodes) ? nodes : []
    return list.find((n) => n.id === id)?.name ?? id
  }
  return (
    <li
      ref={ref}
      className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2 text-sm"
    >
      <span className="min-w-32 flex-1 font-medium break-words">
        {monitor.name}
      </span>
      <span className="min-w-40 flex-[2] font-mono text-xs break-all text-muted-foreground">
        {monitorTarget(monitor)}
      </span>
      <span className="sm:w-20">
        <Badge variant={STATE_VARIANT[state]}>{t(`state.${state}`)}</Badge>
      </span>
      <span
        className="w-28 text-xs text-muted-foreground"
        title={lastIso ? formatAbsoluteTime(lastIso) : undefined}
      >
        {lastIso ? formatRelativeTime(lastIso) : t('never')}
      </span>
      <span
        className="w-14 text-right text-xs tabular-nums"
        aria-label={t('columns.uptime')}
      >
        {uptime === undefined ? t('notAvailable') : `${uptime.toFixed(1)}%`}
      </span>
      {onHistory ? (
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label={t('history.action', { name: monitor.name })}
          onClick={() => {
            onHistory(monitor)
          }}
        >
          <RestoreGlassIcon className="size-5" aria-hidden="true" />
        </Button>
      ) : null}
      {onEdit ? (
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label={t('edit.action', { name: monitor.name })}
          onClick={() => {
            onEdit(monitor)
          }}
        >
          <PencilGlassIcon className="size-5" aria-hidden="true" />
        </Button>
      ) : null}
      {onDuplicate ? (
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label={t('duplicate.action', { name: monitor.name })}
          onClick={() => {
            onDuplicate(monitor)
          }}
        >
          <CopyGlassIcon className="size-5" aria-hidden="true" />
        </Button>
      ) : null}
      {onToggle ? (
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label={t(monitor.enabled ? 'pause.action' : 'resume.action', {
            name: monitor.name,
          })}
          onClick={() => {
            onToggle(monitor)
          }}
        >
          {monitor.enabled ? (
            <PauseGlassIcon className="size-5" aria-hidden="true" />
          ) : (
            <PlayGlassIcon className="size-5" aria-hidden="true" />
          )}
        </Button>
      ) : null}
      {monitor.kind === 'heartbeat' && onRotate ? (
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label={t('rotate.action', { name: monitor.name })}
          onClick={() => {
            onRotate(monitor)
          }}
        >
          <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
        </Button>
      ) : null}
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={t('delete.action', { name: monitor.name })}
        onClick={() => {
          onDelete(monitor)
        }}
      >
        <TrashGlassIcon
          className="size-5 hover:text-destructive"
          aria-hidden="true"
        />
      </Button>
      {cause ? (
        <p className="basis-full text-xs break-words text-destructive">
          {t('cause.label', { cause })}
        </p>
      ) : null}
      {byLocation.length > 0 ? (
        <ul className="flex basis-full flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
          {byLocation.map((r) => (
            <li key={r.location}>
              {locationName(r.location)}: {t(`location.${r.status}`)}
              {r.status === 'ok' ? ` (${r.latency_ms} ms)` : ''}
            </li>
          ))}
        </ul>
      ) : null}
    </li>
  )
}

export function MonitorsList({
  monitors,
  onDelete,
  onRotate,
  onToggle,
  onEdit,
  onDuplicate,
  onHistory,
}: {
  monitors: Monitor[]
  onDelete: (m: Monitor) => void
  onRotate?: (m: Monitor) => void
  onToggle?: (m: Monitor) => void
  onEdit?: (m: Monitor) => void
  onDuplicate?: (m: Monitor) => void
  onHistory?: (m: Monitor) => void
}) {
  const { t } = useTranslation('monitors')
  if (monitors.length === 0) {
    return (
      <EmptyState
        compact
        icon={<InboxGlassIcon className="size-5" />}
        title={t('empty')}
      />
    )
  }
  return (
    <ul
      aria-label={t('title')}
      className="divide-y divide-border rounded-lg border border-border bg-card"
    >
      <li
        aria-hidden
        className="hidden items-center gap-x-4 px-3 py-1.5 text-xs font-medium text-muted-foreground sm:flex"
      >
        <span className="min-w-32 flex-1">{t('columns.name')}</span>
        <span className="min-w-40 flex-[2]">{t('columns.target')}</span>
        <span className="w-20">{t('columns.state')}</span>
        <span className="w-28">{t('columns.lastCheck')}</span>
        <span className="w-14 text-right">{t('columns.uptime')}</span>
        <span className="size-8" />
        {onToggle ? <span className="size-8" /> : null}
        {onEdit ? <span className="size-8" /> : null}
        {onDuplicate ? <span className="size-8" /> : null}
        {onHistory ? <span className="size-8" /> : null}
        {onRotate ? <span className="size-8" /> : null}
      </li>
      {monitors.map((m) => (
        <MonitorRow
          key={m.id}
          monitor={m}
          onDelete={onDelete}
          onRotate={onRotate}
          onToggle={onToggle}
          onEdit={onEdit}
          onDuplicate={onDuplicate}
          onHistory={onHistory}
        />
      ))}
    </ul>
  )
}

// Hidden entirely when the API answers 404/501 (monitors off).
export function MonitorsSection() {
  const { t } = useTranslation('monitors')
  const query = useMonitors()
  const del = useDeleteMonitor()
  const [adding, setAdding] = useState(false)
  const rotate = useRotateMonitorToken()
  const setEnabled = useUpdateMonitor()
  const [editing, setEditing] = useState<Monitor | null>(null)
  const [history, setHistory] = useState<Monitor | null>(null)
  const [duplicating, setDuplicating] = useState<Monitor | null>(null)
  const [pendingDelete, setPendingDelete] = useState<Monitor | null>(null)
  const [pendingRotate, setPendingRotate] = useState<Monitor | null>(null)
  const [rotated, setRotated] = useState<Monitor | null>(null)

  if (!query.isError && !query.data) return null

  return (
    <section aria-labelledby="monitors-title" className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <h2 id="monitors-title" className="text-sm font-medium">
          {t('title')}
        </h2>
        <div className="flex flex-wrap items-center gap-2">
          {query.data ? <WatchAllDomains monitors={query.data} /> : null}
          {query.data ? <ImportMonitors monitors={query.data} /> : null}
          {query.data?.length ? (
            <PauseAllMonitors monitors={query.data} />
          ) : null}
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setAdding((v) => !v)
            }}
          >
            <PlusGlassIcon className="size-5" aria-hidden="true" />
            {adding ? t('cancel') : t('add')}
          </Button>
        </div>
      </div>
      {adding ? (
        <MonitorForm
          onDone={() => {
            setAdding(false)
          }}
        />
      ) : null}
      {duplicating ? (
        <MonitorForm
          key={duplicating.id}
          duplicateOf={duplicating}
          onDone={() => {
            setDuplicating(null)
          }}
        />
      ) : null}
      <MonitorAlertNotice monitors={query.data ?? []} />
      {query.isError ? (
        <LoadError error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <MonitorsList
          monitors={query.data ?? []}
          onDelete={setPendingDelete}
          onRotate={setPendingRotate}
          onEdit={setEditing}
          onDuplicate={setDuplicating}
          onHistory={setHistory}
          onToggle={(m) => {
            setEnabled.mutate(
              { id: m.id, input: { enabled: !m.enabled } },
              {
                onError: (e) => {
                  toast.add({ title: e.message, type: 'error' })
                },
              },
            )
          }}
        />
      )}
      {rotated ? (
        <PingPanel
          monitor={rotated}
          onDone={() => {
            setRotated(null)
          }}
        />
      ) : null}
      <MonitorHistoryModal
        monitor={history}
        onClose={() => {
          setHistory(null)
        }}
      />
      <ModalShell
        open={editing !== null}
        onOpenChange={(open) => {
          if (!open) setEditing(null)
        }}
        size={editing?.kind === 'api' ? 'lg' : 'md'}
        title={t('edit.title', { name: editing?.name ?? '' })}
        subtitle={t('edit.description')}
      >
        {editing ? (
          <MonitorForm
            key={editing.id}
            monitor={editing}
            onDone={() => {
              setEditing(null)
            }}
          />
        ) : null}
      </ModalShell>
      <ConfirmDialog
        open={pendingRotate !== null}
        onOpenChange={(open) => {
          if (!open) setPendingRotate(null)
        }}
        title={t('rotate.title', { name: pendingRotate?.name ?? '' })}
        description={t('rotate.description')}
        confirmLabel={t('rotate.confirm')}
        pendingLabel={t('rotate.pending')}
        tone="destructive"
        pending={rotate.isPending}
        error={rotate.error?.message ?? null}
        onConfirm={() => {
          if (!pendingRotate) return
          rotate.mutate(pendingRotate.id, {
            onSuccess: (m) => {
              setPendingRotate(null)
              setRotated(m)
            },
          })
        }}
      />
      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => {
          if (!open) setPendingDelete(null)
        }}
        title={t('delete.title', { name: pendingDelete?.name ?? '' })}
        description={t('delete.description')}
        confirmLabel={t('delete.confirm')}
        pendingLabel={t('delete.pending')}
        tone="destructive"
        pending={del.isPending}
        error={del.error?.message ?? null}
        onConfirm={() => {
          if (!pendingDelete) return
          const { id, name } = pendingDelete
          del.mutate(id, {
            onSuccess: () => {
              toast.add({ title: t('delete.done', { name }), type: 'success' })
              setPendingDelete(null)
            },
          })
        }}
      />
    </section>
  )
}
