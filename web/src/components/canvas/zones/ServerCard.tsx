import { lazy, Suspense, useState, type DragEvent } from 'react'
import { Link } from '@tanstack/react-router'
import {
  BoxGlassIcon,
  DatabaseGlassIcon,
  ServerGlassIcon,
  ZapGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon } from '@/components/BrandIcon'
import { FillBar } from '@/components/kit/FillBar'
import { StatusPill } from '@/components/kit/StatusPill'
import { TONE } from '@/components/kit/tone'
import { Button } from '@/components/ui/button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { brandSurfaceClass } from '@/lib/engineBrand'
import { formatBytes } from '@/lib/format'
import { cn } from '@/lib/utils'
import { MoveProgress } from './MoveProgress'
import type { NodeAllocation } from '../../../types/placementDecision'
import type { MeshPairStatus } from '../../../types/nodeMoves'
import {
  capacityOf,
  capacityTone,
  serverHealth,
  type ServerHealth,
  type ZoneServer,
  type ZoneWorkload,
} from './zoneModel'
import { useTranslation } from 'react-i18next'
import { statusText } from '../../../lib/statusText'

const ServerCardActions = lazy(() =>
  import('./ServerCardActions').then((m) => ({
    default: m.ServerCardActions,
  })),
)

export const WORKLOAD_MIME = 'application/x-levelrail-workload'

const HEALTH_TONE = {
  healthy: 'success',
  attention: 'warning',
  cordoned: 'warning',
  offline: 'danger',
  pending: 'neutral',
  unknown: 'neutral',
} as const satisfies Record<ServerHealth, string>

export interface ServerLink {
  id: string
  name: string
  status: MeshPairStatus
}

// Verdict for the workload being dragged, from the server's dry run.
export type DropVerdict = 'checking' | 'accepts' | 'refuses' | 'unknown'

const VERDICT_TONE = {
  checking: 'neutral',
  accepts: 'success',
  refuses: 'danger',
  unknown: 'neutral',
} as const satisfies Record<DropVerdict, string>

const reveal = (el: HTMLElement | null) =>
  el?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })

export function ServerCard({
  server,
  arrived,
  allocation,
  links,
  canMove,
  canDrop,
  canManage = false,
  rttMs,
  onMove,
  onWhatIf,
  verdict,
  moves,
  onDrag,
  onDismissMove,
  selected,
  onSelect,
}: {
  server: ZoneServer
  // Just added from this map: highlighted and scrolled into view.
  arrived?: boolean
  allocation?: NodeAllocation
  links: ServerLink[]
  canMove: boolean
  canDrop: boolean
  canManage?: boolean
  // Control plane to server round trip; absent when not measured.
  rttMs?: number
  // target is preset when a workload was dropped on a server.
  onMove: (workload: ZoneWorkload, targetId?: string) => void
  onWhatIf: (server: ZoneServer) => void
  verdict?: DropVerdict
  // Move ids keyed by `kind:name`.
  moves: Record<string, string>
  onDrag: (workload: ZoneWorkload | null) => void
  onDismissMove: (key: string) => void
  // `kind:name` keys picked to move together; no checkboxes without onSelect.
  selected?: ReadonlySet<string>
  onSelect?: (key: string, on: boolean) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  useTranslation('statusText', { useSuspense: false })
  const [over, setOver] = useState(false)
  const node = server.node
  const health = serverHealth(server)
  const name = server.name || t('zones.thisServer')
  const hardware = [node?.agent?.os, node?.agent?.arch]
    .filter(Boolean)
    .join(' / ')

  const accepts = (e: DragEvent) =>
    canDrop &&
    node !== undefined &&
    e.dataTransfer.types.includes(WORKLOAD_MIME)

  return (
    <article
      aria-label={name}
      data-server-id={server.id}
      ref={arrived ? reveal : undefined}
      className={cn(
        'relative z-10 flex w-85 max-w-full flex-col gap-2 rounded-2xl border border-border bg-card p-3 shadow-lg',
        verdict === 'accepts' && 'border-dashed border-ring',
        verdict === 'refuses' && 'opacity-60',
        (over || arrived) && 'border-ring ring-2 ring-ring/40',
      )}
      onDragOver={(e) => {
        if (!accepts(e)) return
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null))
          setOver(false)
      }}
      onDrop={(e) => {
        setOver(false)
        if (!accepts(e)) return
        e.preventDefault()
        const [kind, workload] = e.dataTransfer
          .getData(WORKLOAD_MIME)
          .split(':')
        if ((kind !== 'app' && kind !== 'database') || !workload) return
        if (
          server.workloads.some((w) => w.kind === kind && w.name === workload)
        )
          return
        onMove({ kind, name: workload, nodeId: '' }, server.id)
      }}
    >
      {arrived && !verdict ? (
        <span
          role="status"
          className="pointer-events-none absolute -top-2.5 left-1/2 -translate-x-1/2 rounded-full bg-card"
        >
          <StatusPill tone="success" label={t('zones.arrived')} size="sm" />
        </span>
      ) : null}
      {verdict ? (
        <span
          role="status"
          className="pointer-events-none absolute -top-2.5 left-1/2 -translate-x-1/2 rounded-full bg-card"
        >
          <StatusPill
            tone={VERDICT_TONE[verdict]}
            label={t(`zones.drag.${verdict}`)}
            size="sm"
          />
        </span>
      ) : null}
      <header className="flex items-start gap-2">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-xl border border-border bg-muted/60 shadow-sm">
          <ServerGlassIcon className="size-6" aria-hidden="true" />
        </span>
        <div className="min-w-0 flex-1">
          {node ? (
            <Link
              to="/nodes/$id"
              params={{ id: node.id }}
              className="block rounded-sm text-base font-semibold focus-visible:ring-2 focus-visible:ring-ring"
            >
              <TruncatedText text={name} />
            </Link>
          ) : (
            <TruncatedText text={name} className="text-base font-semibold" />
          )}
          <p className="text-xs text-muted-foreground">
            {[
              server.isLocal ? t('zones.controlPlane') : '',
              node?.zone,
              hardware,
              node?.gpu?.present
                ? t('zones.gpus', { total: node.gpu.gpu_count })
                : '',
            ]
              .filter(Boolean)
              .join(' · ')}
          </p>
        </div>
        <StatusPill
          tone={HEALTH_TONE[health]}
          label={t(`zones.health.${health}`)}
          size="sm"
        />
      </header>

      {capacityOf(server, allocation).map((c) => {
        const label = t(
          c.used === undefined
            ? `zones.reserved.${c.kind}`
            : `zones.meter.${c.kind}`,
        )
        return (
          <div key={c.kind} className="space-y-1">
            <div className="flex justify-between gap-2 text-xs text-muted-foreground">
              <span>{label}</span>
              <span className="tabular-nums">
                {c.used !== undefined
                  ? `${t('zones.meter.of', { used: formatBytes(c.used), total: formatBytes(c.total) })} · `
                  : ''}
                <span className="font-medium text-foreground">
                  {c.percent}%
                </span>
              </span>
            </div>
            <FillBar
              value={c.percent}
              label={label}
              tone={capacityTone(c.percent)}
            />
          </div>
        )
      })}

      {server.workloads.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border p-2 text-center text-xs text-muted-foreground">
          {canDrop && node ? t('zones.dropHere') : t('zones.empty')}
        </p>
      ) : (
        <ul className="space-y-1">
          {server.workloads.map((w) => {
            const Icon = w.kind === 'app' ? BoxGlassIcon : DatabaseGlassIcon
            const key = `${w.kind}:${w.name}`
            const moveId = moves[key]
            const movable = canMove && !moveId
            return (
              <li
                key={key}
                draggable={movable}
                onDragStart={(e) => {
                  e.dataTransfer.setData(WORKLOAD_MIME, key)
                  e.dataTransfer.effectAllowed = 'move'
                  onDrag(w)
                }}
                onDragEnd={() => onDrag(null)}
                className={cn(
                  'flex min-h-10 flex-wrap items-center gap-x-2 gap-y-1 rounded-xl border border-border bg-muted/40 py-0.5 pr-1 pl-2.5 shadow-sm',
                  movable && 'cursor-grab active:cursor-grabbing',
                  selected?.has(key) && 'border-ring bg-accent',
                )}
              >
                {movable && onSelect ? (
                  <input
                    type="checkbox"
                    className="size-4 shrink-0 accent-primary focus-visible:ring-2 focus-visible:ring-ring"
                    aria-label={t('zones.many.select', { name: w.name })}
                    checked={selected?.has(key) ?? false}
                    onChange={(e) => onSelect(key, e.target.checked)}
                  />
                ) : null}
                {w.brand ? (
                  <BrandIcon
                    name={w.brand}
                    className={cn(
                      'size-5 shrink-0',
                      brandSurfaceClass(w.brand),
                    )}
                    aria-hidden
                  />
                ) : (
                  <Icon className="size-5 shrink-0" aria-hidden="true" />
                )}
                <Link
                  to={w.kind === 'app' ? '/apps/$name' : '/databases/$name'}
                  params={{ name: w.name }}
                  aria-label={t('zones.openNamed', { name: w.name })}
                  title={w.name}
                  className="min-w-0 flex-1 rounded-sm py-1 text-sm font-medium break-words hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                >
                  {w.name}
                </Link>
                {w.status && w.status.variant !== 'success' ? (
                  <StatusPill
                    tone={
                      w.status.variant === 'destructive' ? 'danger' : 'neutral'
                    }
                    label={statusText(w.status.label)}
                    size="sm"
                  />
                ) : w.status ? (
                  <span
                    role="img"
                    aria-label={statusText(w.status.label)}
                    title={statusText(w.status.label)}
                    className={cn(
                      'size-2.5 shrink-0 rounded-full',
                      TONE.success.solid,
                    )}
                  />
                ) : null}
                {movable ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    aria-label={t('zones.moveNamed', { name: w.name })}
                    title={t('zones.moveToServer')}
                    onClick={() => onMove(w)}
                  >
                    {t('zones.moveShort')}
                  </Button>
                ) : null}
                {moveId ? (
                  <div className="w-full pr-2 pb-1">
                    <MoveProgress
                      moveId={moveId}
                      name={w.name}
                      onDismiss={() => onDismissMove(key)}
                    />
                  </div>
                ) : null}
              </li>
            )
          })}
        </ul>
      )}

      {server.otherCount > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('zones.otherProjects', { total: server.otherCount })}
        </p>
      ) : null}

      {links.length > 0 ? (
        <ul aria-label={t('zones.links')} className="flex flex-wrap gap-1">
          {links.map((l) => (
            <li key={l.id}>
              <StatusPill
                tone={
                  l.status === 'ok'
                    ? 'success'
                    : l.status === 'down'
                      ? 'danger'
                      : l.status === 'degraded'
                        ? 'warning'
                        : 'neutral'
                }
                label={t(`zones.link.${l.status}`, { name: l.name })}
                size="sm"
              />
            </li>
          ))}
        </ul>
      ) : null}

      {node ? (
        <div className="mt-auto flex flex-col gap-2">
          <Suspense fallback={null}>
            <ServerCardActions
              node={node}
              total={server.workloads.length + server.otherCount}
              rttMs={rttMs}
              canPause={canManage}
              canDrain={canManage && canDrop && !server.isLocal}
            />
          </Suspense>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => onWhatIf(server)}
          >
            <ZapGlassIcon className="size-4" aria-hidden="true" />
            {t('zones.whatIf')}
          </Button>
        </div>
      ) : null}
    </article>
  )
}

// ref: c99c3a15b14c
