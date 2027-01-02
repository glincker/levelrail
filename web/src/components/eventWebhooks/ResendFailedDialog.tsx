import { LoadError } from '@/components/LoadError'
import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatDateTime } from '@/lib/formatDate'
import { ApiError } from '../../lib/apiError'
import {
  DELIVERY_READ_LIMIT,
  eventWebhookKeys,
  fetchEventDeliveries,
  fetchEventWebhooks,
  replayEventDelivery,
  sendEventWebhookTest,
} from '../../queries/eventWebhooks'
import type { EventWebhookDelivery } from '../../types/eventWebhooks'

const RECENT_HOURS = 24
const ROW_ESTIMATE = 72

function envNumber(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

type ResultState =
  | 'waiting'
  | 'sending'
  | 'delivered'
  | 'failed'
  | 'retrying'
  | 'unclear'
  | 'refused'
  | 'delivered_elsewhere'
  | 'queued_elsewhere'
  | 'gone'
  | 'unread'
  | 'stopped'

interface Outcome {
  state: ResultState
  status?: number
  message?: string
  denied?: boolean
}

type Row = EventWebhookDelivery & { outcome: Outcome }

const PROBLEMS: ResultState[] = [
  'failed',
  'retrying',
  'unclear',
  'refused',
  'unread',
]
const NOT_SENT: ResultState[] = [
  'refused',
  'delivered_elsewhere',
  'queued_elsewhere',
  'gone',
  'unread',
  'stopped',
]

// A transport error text can carry the endpoint address, which may hold a token.
const redact = (text: string) =>
  text.replace(/\bhttps?:\/\/[^\s"']+/gi, '<url>')

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

async function readState(webhookId: string) {
  const [hooks, deliveries] = await Promise.all([
    fetchEventWebhooks(),
    fetchEventDeliveries(webhookId, DELIVERY_READ_LIMIT),
  ])
  const webhook = hooks.find((h) => h.id === webhookId)
  if (!webhook) throw new ApiError(404, 'event webhook not found')
  return { webhook, deliveries, readAt: Date.now() }
}

async function readOne(webhookId: string, deliveryId: string) {
  const list = await fetchEventDeliveries(webhookId, DELIVERY_READ_LIMIT)
  return list.find((d) => d.id === deliveryId)
}

// Queued is not delivered, so the row is read until the server has tried it once.
async function settle(
  webhookId: string,
  deliveryId: string,
  alive: () => boolean,
): Promise<Outcome> {
  const env = import.meta.env
  const poll = envNumber(env.VITE_WEBHOOK_RESEND_POLL_MS, 1000)
  const end = Date.now() + envNumber(env.VITE_WEBHOOK_RESEND_WAIT_MS, 30_000)
  while (alive()) {
    await new Promise((resolve) => setTimeout(resolve, poll))
    try {
      const d = await readOne(webhookId, deliveryId)
      if (d?.state === 'delivered') return { state: 'delivered' }
      if (d?.state === 'dead') {
        return { state: 'failed', status: d.response_status }
      }
      if (d && d.attempts > 0) {
        return { state: 'retrying', status: d.response_status }
      }
    } catch {
      // Read again until the wait runs out.
    }
    if (Date.now() >= end) break
  }
  return { state: 'unclear' }
}

// The state is read right before sending, and an uncertain request is never repeated.
async function resendOne(
  webhookId: string,
  deliveryId: string,
  alive: () => boolean,
): Promise<Outcome> {
  let before: EventWebhookDelivery | undefined
  try {
    before = await readOne(webhookId, deliveryId)
  } catch {
    return { state: 'unread' }
  }
  if (!before) return { state: 'gone' }
  if (before.state === 'delivered') return { state: 'delivered_elsewhere' }
  if (before.state === 'pending') return { state: 'queued_elsewhere' }
  if (!alive()) return { state: 'stopped' }
  try {
    await replayEventDelivery(deliveryId)
  } catch (error) {
    if (error instanceof ApiError && error.status < 500) {
      return {
        state: 'refused',
        message: error.message,
        denied: error.status === 401 || error.status === 403,
      }
    }
    const after = await readOne(webhookId, deliveryId).catch(() => undefined)
    const untouched =
      after?.state === 'dead' && after.updated_at === before.updated_at
    if (!after || untouched) return { state: 'unclear' }
  }
  return settle(webhookId, deliveryId, alive)
}

export function ResendFailedDialog({
  webhookId,
  onClose,
}: {
  webhookId: string
  onClose: () => void
}) {
  const { t } = useTranslation('eventWebhooks')
  const queryClient = useQueryClient()
  const [unticked, setUnticked] = useState<ReadonlySet<string>>(new Set())
  const [recentOnly, setRecentOnly] = useState(false)
  const [busy, setBusy] = useState(false)
  const [rows, setRows] = useState<Row[] | null>(null)
  const [testProblem, setTestProblem] = useState<string | null>(null)
  const [confirmClose, setConfirmClose] = useState(false)
  const listRef = useRef<HTMLDivElement>(null)
  // Leaving or closing stops the requests that were not sent yet.
  const alive = useRef(true)
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  const read = useQuery({
    queryKey: [...eventWebhookKeys.all, 'resend', webhookId],
    queryFn: () => readState(webhookId),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  })
  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !busy,
    enableBeforeUnload: () => busy,
    withResolver: true,
  })

  const failed = (read.data?.deliveries ?? [])
    .filter((d) => d.state === 'dead')
    .sort((a, b) => a.created_at.localeCompare(b.created_at))
  const cutoff = (read.data?.readAt ?? 0) - RECENT_HOURS * 3_600_000
  const shown = recentOnly
    ? failed.filter((d) => Date.parse(d.created_at) >= cutoff)
    : failed
  const chosen = shown.filter((d) => !unticked.has(d.id))
  const cut = (read.data?.deliveries.length ?? 0) >= DELIVERY_READ_LIMIT
  const count = rows ? rows.length : shown.length

  const virtualizer = useVirtualizer({
    count,
    getScrollElement: () => listRef.current,
    estimateSize: () => ROW_ESTIMATE,
    overscan: 8,
  })

  function toggle(id: string, on: boolean) {
    const next = new Set(unticked)
    if (on) next.delete(id)
    else next.add(id)
    setUnticked(next)
  }

  async function run() {
    const queue: Row[] = chosen.map((d) => ({
      ...d,
      outcome: { state: 'waiting' },
    }))
    setBusy(true)
    setTestProblem(null)
    setConfirmClose(false)
    try {
      // The server's error text is not shown: it can contain the endpoint address.
      const test = await sendEventWebhookTest(webhookId)
      if (!test.ok) {
        setTestProblem(
          test.status
            ? t('resend.testStatus', { status: test.status })
            : t('resend.testNoAnswer'),
        )
        setBusy(false)
        return
      }
    } catch (error) {
      setTestProblem(
        error instanceof ApiError && error.status < 500
          ? redact(error.message)
          : t('resend.testNoAnswer'),
      )
      setBusy(false)
      return
    }
    const stopAfter = envNumber(
      import.meta.env.VITE_WEBHOOK_RESEND_STOP_AFTER,
      3,
    )
    let inARow = 0
    setRows([...queue])
    for (const [index, row] of queue.entries()) {
      if (!alive.current) break
      if (inARow >= stopAfter) {
        queue[index] = { ...row, outcome: { state: 'stopped' } }
        continue
      }
      queue[index] = { ...row, outcome: { state: 'sending' } }
      setRows([...queue])
      const outcome = await resendOne(webhookId, row.id, () => alive.current)
      queue[index] = { ...row, outcome }
      if (outcome.denied) inARow = stopAfter
      else if (PROBLEMS.includes(outcome.state)) inARow += 1
      else if (outcome.state === 'delivered') inARow = 0
      setRows([...queue])
    }
    setRows([...queue])
    setBusy(false)
    await queryClient.invalidateQueries({
      queryKey: eventWebhookKeys.list(),
    })
    await queryClient.invalidateQueries({
      queryKey: eventWebhookKeys.deliveries(webhookId),
    })
  }

  function close() {
    if (busy) setConfirmClose(true)
    else onClose()
  }

  const tally = (states: ResultState[]) =>
    (rows ?? []).filter((r) => states.includes(r.outcome.state)).length
  const finished = tally(['waiting', 'sending'])

  function outcomeText({ state, status, message }: Outcome) {
    const text = t(`resend.state.${state}`, {
      status: status || t('deliveries.noStatus'),
    })
    return message ? `${text}: ${redact(message)}` : text
  }

  return (
    <>
      <ModalShell
        open
        onOpenChange={(open) => {
          if (!open) close()
        }}
        keepOpenOnOutsidePress
        size="md"
        title={t('resend.title', { name: read.data?.webhook.name ?? '' })}
        subtitle={t('resend.subtitle')}
        focusBody
      >
        <div className="grid gap-3 text-sm">
          {read.data && !read.data.webhook.enabled ? (
            <p role="alert" className="text-warning">
              {t('resend.disabled')}
            </p>
          ) : null}
          {read.isPending ? (
            <p role="status" className="text-muted-foreground">
              {t('resend.reading')}
            </p>
          ) : null}
          {read.isError ? (
            <LoadError
              title={t('resend.readFailed', {
                message: redact(read.error.message),
              })}
              error={read.error}
              onRetry={() => void read.refetch()}
            />
          ) : null}
          {read.data && !rows ? (
            <>
              <p>{t('resend.repeat')}</p>
              {cut ? (
                <p className="text-warning">
                  {t('resend.cut', { limit: DELIVERY_READ_LIMIT })}
                </p>
              ) : null}
              {failed.length === 0 ? (
                <p>{t('resend.none')}</p>
              ) : (
                <label className="flex items-center gap-2">
                  <Checkbox
                    checked={recentOnly}
                    disabled={busy}
                    onCheckedChange={setRecentOnly}
                  />
                  {t('resend.recentOnly', { hours: RECENT_HOURS })}
                </label>
              )}
            </>
          ) : null}
          {count > 0 ? (
            <div ref={listRef} className="max-h-64 overflow-y-auto">
              <ul
                aria-label={t('resend.listLabel')}
                className="relative"
                style={{ height: virtualizer.getTotalSize() }}
              >
                {virtualizer.getVirtualItems().map((item) => {
                  const result = rows?.[item.index]
                  const d = result ?? shown[item.index]
                  if (!d) return null
                  const time = formatDateTime(d.created_at)
                  return (
                    <li
                      key={d.id}
                      ref={virtualizer.measureElement}
                      data-index={item.index}
                      className="absolute inset-x-0 top-0 flex items-start gap-2 py-1"
                      style={{ transform: `translateY(${item.start}px)` }}
                    >
                      {rows ? null : (
                        <Checkbox
                          className="mt-0.5"
                          aria-label={t('resend.pick', {
                            type: d.event_type,
                            time,
                          })}
                          checked={!unticked.has(d.id)}
                          disabled={busy}
                          onCheckedChange={(on) => toggle(d.id, on)}
                        />
                      )}
                      <span className="grid min-w-0 gap-0.5">
                        <span className="break-all">
                          <span className="font-mono">{d.event_type}</span>{' '}
                          <span className="text-muted-foreground">{time}</span>
                        </span>
                        <span className="text-xs break-all text-muted-foreground">
                          {d.event_id}
                          {d.last_error ? ` · ${redact(d.last_error)}` : ''}
                        </span>
                        {result ? (
                          <span
                            className={
                              PROBLEMS.includes(result.outcome.state)
                                ? 'break-all text-destructive'
                                : 'text-muted-foreground'
                            }
                          >
                            {outcomeText(result.outcome)}
                          </span>
                        ) : null}
                      </span>
                    </li>
                  )
                })}
              </ul>
            </div>
          ) : null}
          {testProblem ? (
            <p role="alert" className="break-all text-destructive">
              {t('resend.testFailed', { message: testProblem })}
            </p>
          ) : null}
          <div role="status" className="grid gap-1">
            {busy ? (
              <p className="text-muted-foreground">
                {rows
                  ? t('resend.progress', {
                      done: rows.length - finished,
                      total: rows.length,
                    })
                  : t('resend.testing')}{' '}
                {t('resend.keepOpen')}
              </p>
            ) : rows ? (
              <>
                <p
                  role={tally(['failed', 'retrying']) > 0 ? 'alert' : undefined}
                  className="font-medium"
                >
                  {t('resend.summary', {
                    delivered: tally(['delivered']),
                    failed: tally(['failed', 'retrying']),
                    unclear: tally(['unclear']),
                    unsent: tally(NOT_SENT),
                  })}
                </p>
                {tally(['stopped']) > 0 ? (
                  <p role="alert" className="text-destructive">
                    {t('resend.stopped')}
                  </p>
                ) : null}
              </>
            ) : null}
          </div>
          <ModalFooter>
            <Button type="button" variant="outline" onClick={close}>
              {t(rows ? 'resend.close' : 'resend.cancel')}
            </Button>
            {rows ? null : (
              <Button
                type="button"
                disabled={busy || !read.data || chosen.length === 0}
                onClick={() => {
                  void run()
                }}
              >
                {t('resend.action', { total: chosen.length })}
              </Button>
            )}
          </ModalFooter>
        </div>
      </ModalShell>
      <ConfirmDialog
        open={blocker.status === 'blocked' || (confirmClose && busy)}
        onOpenChange={(open) => {
          if (open) return
          setConfirmClose(false)
          if (blocker.status === 'blocked') blocker.reset()
        }}
        title={t('resend.leaveTitle')}
        description={t('resend.leaveBody')}
        confirmLabel={t('resend.leave')}
        cancelLabel={t('resend.stay')}
        onConfirm={() => {
          alive.current = false
          onClose()
          if (blocker.status === 'blocked') blocker.proceed()
        }}
      />
    </>
  )
}

// ref: 319422385d74
