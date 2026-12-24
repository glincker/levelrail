import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { ApiError, readErrorMessage } from '../../lib/apiError'
import {
  fetchUpdateCenter,
  updateCenterKey,
  type UpdateCenter,
  type UpdateClassId,
  type UpdateItem,
} from '../../queries/updateCenter'
import type { BulkUpgradeResponse } from '../../queries/templateUpgrade'
import type { DatabaseUpgrades, UpgradeRun } from '../../types/databaseUpgrades'

const POLL_MS = 3_000
// Reads in a row that may fail before a started run counts as lost.
const MAX_READ_ERRORS = 5

type Status =
  | 'waiting'
  | 'running'
  | 'done'
  | 'failed'
  | 'skipped'
  | 'pending'
  | 'unknown'
  | 'notAttempted'

interface Row {
  classId: UpdateClassId
  item: UpdateItem
  status: Status
  message?: string
  // Binds a template apply to what its dry run showed.
  token?: string
}

type Outcome = Pick<Row, 'status' | 'message'>

async function call<T>(url: string, body?: unknown): Promise<T> {
  const res = await fetch(
    url,
    body === undefined
      ? undefined
      : {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

const sleep = () => new Promise((resolve) => setTimeout(resolve, POLL_MS))

const bulkUrl = '/api/v1/template-upgrades/bulk'
const dbUrl = (id: string) => `/api/v1/databases/${encodeURIComponent(id)}`
const runUrl = (id: string) =>
  `/api/v1/apps/${encodeURIComponent(id)}/template-upgrade/run`

interface TemplateRun {
  state: string
  message?: string
  started_at?: string
  from_revision: number
}

async function dryRun(row: Row): Promise<Row> {
  if (row.classId !== 'templates') return row
  try {
    const res = await call<BulkUpgradeResponse>(bulkUrl, {
      apps: [row.item.id],
      dry_run: true,
    })
    const planned = res.results.find((r) => r.app_id === row.item.id)
    if (planned?.status === 'planned') {
      return { ...row, token: res.confirm_token }
    }
    return { ...row, status: 'skipped', message: planned?.message }
  } catch (err) {
    return { ...row, status: 'skipped', message: errorText(err) }
  }
}

const errorText = (err: unknown) =>
  err instanceof Error ? err.message : String(err)

function unchanged(center: UpdateCenter, row: Row): boolean {
  const now = center.classes
    .find((c) => c.class === row.classId)
    ?.items.find((i) => i.id === row.item.id)
  return Boolean(
    now?.bulk &&
    now.current === row.item.current &&
    now.target === row.item.target,
  )
}

// Polls until settle reports an outcome, riding out short read failures.
async function follow<T>(
  url: string,
  settle: (data: T) => Outcome | undefined,
  stopped: () => boolean,
): Promise<Outcome> {
  let misses = 0
  while (!stopped()) {
    try {
      const out = settle(await call<T>(url))
      if (out) return out
      misses = 0
    } catch (err) {
      misses += 1
      if (misses >= MAX_READ_ERRORS) {
        return { status: 'unknown', message: errorText(err) }
      }
    }
    await sleep()
  }
  return { status: 'pending' }
}

// Without an answer from the server the run may have started all the same.
const startFailure = (err: unknown): Outcome => ({
  status: err instanceof ApiError ? 'failed' : 'unknown',
  message: errorText(err),
})

// Follows the run this call started, never the database's previous one.
async function applyDatabase(
  row: Row,
  stopped: () => boolean,
): Promise<Outcome> {
  const run = await call<UpgradeRun>(`${dbUrl(row.item.id)}/upgrade-now`, {
    version: row.item.target,
    confirm: row.item.id,
  })
  return follow<DatabaseUpgrades>(
    `${dbUrl(row.item.id)}/upgrades`,
    (data) => {
      const mine = data.history.find((h) => h.id === run.id)
      if (mine?.state === 'succeeded') return { status: 'done' }
      if (mine?.state === 'failed' || mine?.state === 'reverted') {
        return { status: 'failed', message: mine.reason }
      }
      return undefined
    },
    stopped,
  )
}

async function applyTemplate(
  row: Row,
  stopped: () => boolean,
): Promise<Outcome> {
  // No earlier run is normal.
  const before = await call<TemplateRun>(runUrl(row.item.id)).catch(() => null)
  const res = await call<BulkUpgradeResponse>(bulkUrl, {
    apps: [row.item.id],
    dry_run: false,
    confirm_token: row.token,
  })
  const started = res.results.find((r) => r.app_id === row.item.id)
  if (started?.status !== 'started') {
    return { status: 'failed', message: started?.message }
  }
  return follow<TemplateRun>(
    runUrl(row.item.id),
    (run) => {
      const mine =
        run.started_at !== before?.started_at ||
        run.from_revision !== before?.from_revision
      if (!mine || run.state === 'watching') return undefined
      return run.state === 'succeeded'
        ? { status: 'done' }
        : { status: 'failed', message: run.message ?? run.state }
    },
    stopped,
  )
}

export default function BulkApplyDialog({
  data,
  onClose,
}: {
  data: UpdateCenter
  onClose: () => void
}) {
  const { t } = useTranslation('updateCenter')
  const queryClient = useQueryClient()
  // The plan is fixed when the dialog opens, so a background refetch cannot change it.
  const [shown] = useState(() =>
    data.classes.flatMap((c) =>
      c.items.map((item) => ({ classId: c.class, item })),
    ),
  )
  const [rows, setRows] = useState<Row[] | null>(null)
  const [running, setRunning] = useState(false)
  const [finished, setFinished] = useState(false)
  const stop = useRef(false)

  useEffect(() => {
    stop.current = false
    let live = true
    void Promise.all(
      shown
        .filter((r) => r.item.bulk)
        .map((r) => dryRun({ ...r, status: 'waiting' })),
    ).then((next) => {
      if (live) setRows(next)
    })
    return () => {
      live = false
      stop.current = true
    }
  }, [shown])

  const ready = rows?.filter((r) => r.status === 'waiting') ?? []
  const excluded = shown.filter((r) => !r.item.bulk)

  async function run(plan: Row[]) {
    setRunning(true)
    const set = (row: Row, out: Outcome) => {
      setRows(
        (prev) =>
          prev?.map((r) =>
            r.classId === row.classId && r.item.id === row.item.id
              ? { ...r, ...out }
              : r,
          ) ?? null,
      )
    }
    const stopped = () => stop.current
    let lost = false
    for (const row of plan) {
      if (lost || stopped()) {
        set(row, { status: 'notAttempted' })
        continue
      }
      set(row, { status: 'running' })
      try {
        if (!unchanged(await fetchUpdateCenter(), row)) {
          set(row, { status: 'skipped', message: t('bulk.changed') })
          continue
        }
        const apply =
          row.classId === 'databases' ? applyDatabase : applyTemplate
        const out = await apply(row, stopped).catch(startFailure)
        lost = out.status === 'unknown'
        set(row, out)
      } catch (err) {
        set(row, { status: 'failed', message: errorText(err) })
      }
    }
    setRunning(false)
    setFinished(true)
    await queryClient.invalidateQueries({ queryKey: updateCenterKey })
  }

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next && !running) onClose()
      }}
      size="md"
      title={t('bulk.title')}
      subtitle={t('bulk.subtitle')}
      focusBody
    >
      <div className="grid gap-4 text-sm">
        {rows === null ? (
          <p role="status">{t('bulk.checking')}</p>
        ) : (
          <ul className="divide-y" aria-live="polite">
            {rows.map((r) => (
              <li key={`${r.classId}/${r.item.id}`} className="py-2">
                <p className="flex flex-wrap justify-between gap-2">
                  <span className="font-medium">{r.item.name}</span>
                  <span>{t(`bulk.status.${r.status}`)}</span>
                </p>
                <p className="break-all font-mono text-xs text-muted-foreground">
                  {[r.item.current, r.item.target].join(' -> ')}
                </p>
                <p className="break-words text-xs text-muted-foreground">
                  {r.message ??
                    t(
                      r.classId === 'databases'
                        ? 'bulk.restartsDatabase'
                        : 'bulk.redeploysApp',
                    )}
                </p>
              </li>
            ))}
          </ul>
        )}
        {excluded.length > 0 ? (
          <div>
            <h3 className="font-medium">{t('bulk.skipped')}</h3>
            <ul className="mt-1 space-y-1 text-xs text-muted-foreground">
              {excluded.map((r) => (
                <li key={`${r.classId}/${r.item.id}`} className="break-words">
                  <span className="font-medium">{r.item.name}</span>
                  {r.item.skip ? `: ${r.item.skip}` : null}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        <ModalFooter>
          {running ? (
            <Button
              variant="outline"
              onClick={() => {
                stop.current = true
              }}
            >
              {t('bulk.stop')}
            </Button>
          ) : (
            <Button variant="outline" onClick={onClose}>
              {t('bulk.close')}
            </Button>
          )}
          {finished ? null : (
            <Button
              disabled={running || ready.length === 0}
              onClick={() => {
                void run(ready)
              }}
            >
              {t('bulk.confirm', { total: ready.length })}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: b91d33c2e567
