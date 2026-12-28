import { useEffect, useRef, useState } from 'react'
import { useQueries, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BoxGlassIcon, DatabaseGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  movePreviewQueryOptions,
  startNodeMove,
  waitForNodeMove,
} from '../../../queries/nodeMoves'
import { MovePreviewFacts } from './MovePreviewFacts'
import { wasCancelled } from './moveState'
import type { ZoneServer, ZoneWorkload } from './zoneModel'

type Result =
  | { state: 'moving' | 'moved' | 'cancelled' }
  | { state: 'stopped'; reason: string }

const keyOf = (w: ZoneWorkload) => `${w.kind}:${w.name}`

// Apps may depend on a database picked with them, so databases go first.
function moveOrder(items: ZoneWorkload[]): ZoneWorkload[] {
  return [...items].sort(
    (a, b) =>
      Number(a.kind === 'app') - Number(b.kind === 'app') ||
      a.name.localeCompare(b.name),
  )
}

const holds = (server: ZoneServer | undefined, w: ZoneWorkload) =>
  server?.workloads.some((x) => keyOf(x) === keyOf(w)) ?? false

// One dry run per item, then one move at a time until the first refusal.
export function MoveManyDialog({
  open,
  items,
  servers,
  onStarted,
  onClose,
}: {
  open: boolean
  items: ZoneWorkload[]
  servers: ZoneServer[]
  onStarted: (key: string, moveId: string) => void
  // running: the queue is still going, so the caller must keep this mounted.
  onClose: (running: boolean) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const { t: tm } = useTranslation('nodeMove')
  const client = useQueryClient()
  const ordered = moveOrder(items)
  const targets = servers.filter((s) => s.node)
  const [chosen, setChosen] = useState(
    () =>
      (targets.find((s) => !items.some((w) => holds(s, w))) ?? targets[0])
        ?.id ?? '',
  )
  const target = targets.find((s) => s.id === chosen)
  // Frozen at start: finished moves change which server holds what.
  const [run, setRun] = useState<{
    there: ReadonlySet<string>
    queue: string[]
    done: boolean
  } | null>(null)
  const [results, setResults] = useState<Record<string, Result>>({})
  const abort = useRef<AbortController | null>(null)
  useEffect(() => () => abort.current?.abort(), [])

  const there =
    run?.there ?? new Set(ordered.filter((w) => holds(target, w)).map(keyOf))
  const wanted = ordered.filter((w) => !there.has(keyOf(w)))
  const previews = useQueries({
    queries: wanted.map((w) => ({
      ...movePreviewQueryOptions(w.kind, w.name, chosen),
      enabled: run === null && chosen !== '',
    })),
  })
  const checking = previews.some((p) => p.isFetching || p.isPending)
  const refusedAt = previews.findIndex((p) => p.data?.allowed !== true)
  const movable = refusedAt < 0 ? wanted : wanted.slice(0, refusedAt)
  const running = run !== null && !run.done

  async function start() {
    const controller = new AbortController()
    abort.current = controller
    const queue = movable
    setRun({ there, queue: queue.map(keyOf), done: false })
    const set = (key: string, result: Result) =>
      setResults((prev) => ({ ...prev, [key]: result }))
    for (const w of queue) {
      if (controller.signal.aborted) return
      const key = keyOf(w)
      set(key, { state: 'moving' })
      try {
        const started = await startNodeMove(w.kind, w.name, chosen)
        onStarted(key, started.id)
        const end = await waitForNodeMove(client, started, controller.signal)
        if (end.status !== 'succeeded') {
          set(
            key,
            wasCancelled(end)
              ? { state: 'cancelled' }
              : {
                  state: 'stopped',
                  reason: end.error || tm('move.failedFallback'),
                },
          )
          break
        }
        set(key, { state: 'moved' })
      } catch (err) {
        if (controller.signal.aborted) return
        set(key, {
          state: 'stopped',
          reason: err instanceof Error ? err.message : String(err),
        })
        break
      }
    }
    setRun((prev) => (prev ? { ...prev, done: true } : prev))
  }

  function detail(w: ZoneWorkload) {
    const key = keyOf(w)
    if (there.has(key)) return <p>{t('zones.many.already')}</p>
    if (run) {
      const result = results[key]
      if (!result)
        return (
          <p>
            {t(
              running && run.queue.includes(key)
                ? 'zones.many.queued'
                : 'zones.many.notMoved',
            )}
          </p>
        )
      return result.state === 'stopped' ? (
        <p className="break-words text-destructive">
          {t('zones.many.stopped', { reason: result.reason })}
        </p>
      ) : (
        <p>{t(`zones.many.${result.state}`)}</p>
      )
    }
    const index = wanted.indexOf(w)
    const preview = previews[index]
    if (!preview || preview.isFetching || preview.isPending)
      return <p>{t('zones.move.checking')}</p>
    if (preview.isError)
      return (
        <p role="alert" className="text-destructive">
          {t('zones.move.noCheck', { reason: preview.error.message })}
        </p>
      )
    return (
      <>
        <MovePreviewFacts preview={preview.data} />
        {refusedAt >= 0 && index > refusedAt && preview.data.allowed ? (
          <p className="text-destructive">{t('zones.many.blocked')}</p>
        ) : null}
      </>
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose(running)
      }}
      size="md"
      title={t('zones.many.title')}
      subtitle={t('zones.many.subtitle')}
    >
      <div className="space-y-3 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <label htmlFor="canvas-move-many-target" className="font-medium">
            {t('zones.many.target')}
          </label>
          <NativeSelect
            id="canvas-move-many-target"
            value={chosen}
            disabled={run !== null}
            onChange={(e) => setChosen(e.target.value)}
          >
            {targets.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </NativeSelect>
        </div>
        <ol aria-live="polite" className="space-y-2">
          {ordered.map((w) => {
            const Icon = w.kind === 'app' ? BoxGlassIcon : DatabaseGlassIcon
            return (
              <li
                key={keyOf(w)}
                aria-label={w.name}
                className="space-y-1 rounded-lg border border-border bg-muted/30 p-3"
              >
                <p className="flex items-center gap-2 font-medium">
                  <Icon className="size-4 shrink-0" aria-hidden="true" />
                  <span className="min-w-0 break-words">{w.name}</span>
                </p>
                <div className="text-muted-foreground">{detail(w)}</div>
              </li>
            )
          })}
        </ol>
        {running ? (
          <p className="text-xs text-muted-foreground">
            {t('zones.many.keepOpen')}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          onClick={() => onClose(running)}
        >
          {tm(run ? 'move.close' : 'move.cancel')}
        </Button>
        {run === null && !checking && refusedAt >= 0 ? (
          <Button
            type="button"
            variant="outline"
            onClick={() => previews.forEach((p) => void p.refetch())}
          >
            {t('zones.move.again')}
          </Button>
        ) : null}
        {run === null ? (
          <Button
            type="button"
            disabled={checking || movable.length === 0}
            onClick={() => void start()}
          >
            {t('zones.many.start', { total: movable.length })}
          </Button>
        ) : null}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 8058c0384d38
