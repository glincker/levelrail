import { useEffect, useId, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { ApiError } from '../../lib/apiError'
import { getTeamScope, useTeamScope } from '../../lib/teamScope'
import {
  notificationChannelKeys,
  testExistingNotificationChannel,
} from '../../queries/notificationChannels'
import type {
  NotificationChannel,
  NotificationChannelKind,
} from '../../types/notificationChannel'
import { maskNotifyUrl } from '../alertRulesFormat'
import { EditNotificationChannelDialog } from '../EditNotificationChannelDialog'
import { CHANNEL_KIND_LABEL } from '../notificationChannelKind'

const DEFAULT_TIMEOUT_MS = 30_000
// A test through these can wake someone, so they are opt in.
const PAGER_KINDS: NotificationChannelKind[] = [
  'pagerduty',
  'opsgenie',
  'pushover',
]
const STOP_STATUSES = [401, 403, 429]

type State =
  | 'waiting'
  | 'sending'
  | 'accepted'
  | 'failed'
  | 'refused'
  | 'unclear'
  | 'notSent'

interface Result {
  state: State
  message?: string
}

// A server message can quote the destination, which is often the credential.
function scrub(message: string, target: string): string {
  const text = target ? message.split(target).join('(hidden)') : message
  return text
    .replace(/\b[a-z][a-z0-9+.-]*:\/\/\S+/gi, '(hidden)')
    .replace(/[^\s<>"'@]+@[^\s<>"'@]+\.[a-z]{2,}/gi, '(hidden)')
}

// A 502 with this API's own error text means the send failed. A bare proxy 502
// gets the client fallback text, and a service timeout may still have delivered.
function sendState(err: ApiError): State {
  // 501 is the server saying testing is off, so nothing was sent.
  if (err.status < 500 || err.status === 501) return 'refused'
  const reason = /^test notification failed: (?!\d{3}$)(.*)/s.exec(err.message)
  if (err.status !== 502 || !reason) return 'unclear'
  return /timeout|timed out|deadline exceeded/i.test(reason[1] ?? '')
    ? 'unclear'
    : 'failed'
}

async function testWithTimeout(id: string): Promise<void> {
  const env = Number(import.meta.env.VITE_CHANNEL_TEST_TIMEOUT_MS)
  const ms = Number.isFinite(env) && env > 0 ? env : DEFAULT_TIMEOUT_MS
  let timer: ReturnType<typeof setTimeout> | undefined
  try {
    await Promise.race([
      testExistingNotificationChannel(id),
      new Promise<never>((_resolve, reject) => {
        timer = setTimeout(() => {
          reject(new Error('timeout'))
        }, ms)
      }),
    ])
  } finally {
    clearTimeout(timer)
  }
}

// An ended session must still reach sign in.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

export default function TestChannelsDialog({
  channels,
  onClose,
}: {
  channels: NotificationChannel[]
  onClose: () => void
}) {
  const { t } = useTranslation('settings')
  const id = useId()
  const queryClient = useQueryClient()
  const scope = useTeamScope()
  // Snapshots: a refetch or an organization switch must not change this run.
  const [list] = useState(channels)
  const [openedScope] = useState(scope)
  const [picked, setPicked] = useState(
    () =>
      new Set(
        channels
          .filter((c) => c.enabled && !PAGER_KINDS.includes(c.kind))
          .map((c) => c.id),
      ),
  )
  const [results, setResults] = useState<Map<string, Result> | null>(null)
  const [busy, setBusy] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [closing, setClosing] = useState(false)
  const [denied, setDenied] = useState(false)
  const alive = useRef(true)

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !busy,
    enableBeforeUnload: () => busy,
    withResolver: true,
  })

  const switched =
    scope.team !== openedScope.team || scope.project !== openedScope.project
  const selected = list.filter((c) => picked.has(c.id))
  const names = selected.map((c) => c.name).join(', ')
  const byTarget = new Map<string, NotificationChannel[]>()
  for (const c of selected) {
    if (c.kind === 'webpush' || !c.notify_url) continue
    byTarget.set(c.notify_url, [...(byTarget.get(c.notify_url) ?? []), c])
  }
  const shared = [...byTarget.values()].filter((group) => group.length > 1)
  const count = (state: State) =>
    [...(results?.values() ?? [])].filter((r) => r.state === state).length

  async function run() {
    setConfirming(false)
    setBusy(true)
    const next = new Map<string, Result>(
      selected.map((c) => [c.id, { state: 'waiting' }]),
    )
    const set = (channelId: string, result: Result) => {
      next.set(channelId, result)
      setResults(new Map(next))
    }
    setResults(new Map(next))
    let stopped = false
    for (const channel of selected) {
      const now = getTeamScope()
      stopped ||=
        !alive.current ||
        now.team !== openedScope.team ||
        now.project !== openedScope.project
      if (stopped) {
        set(channel.id, { state: 'notSent' })
        continue
      }
      set(channel.id, { state: 'sending' })
      try {
        await testWithTimeout(channel.id)
        set(channel.id, { state: 'accepted' })
      } catch (err) {
        if (!(err instanceof ApiError)) {
          set(channel.id, { state: 'unclear' })
          continue
        }
        set(channel.id, {
          state: sendState(err),
          message: scrub(err.message, channel.notify_url),
        })
        if (STOP_STATUSES.includes(err.status)) {
          stopped = true
          setDenied(true)
        }
      }
    }
    setBusy(false)
    void queryClient.invalidateQueries({
      queryKey: notificationChannelKeys.all,
    })
  }

  function close() {
    if (busy) setClosing(true)
    else onClose()
  }

  const blocked = blocker.status === 'blocked'

  return (
    <>
      <ModalShell
        open
        onOpenChange={(open) => {
          if (!open) close()
        }}
        keepOpenOnOutsidePress
        size="md"
        title={t('channelsPage.testAll.title')}
        subtitle={t('channelsPage.testAll.subtitle')}
        focusBody
      >
        <div className="grid gap-3">
          <ul className="grid gap-2">
            {list.map((channel) => {
              const result = results?.get(channel.id)
              const nameId = `${id}-${channel.id}`
              const failed =
                result?.state === 'failed' ||
                result?.state === 'refused' ||
                result?.state === 'unclear'
              const live = channels.find((c) => c.id === channel.id)
              return (
                <li key={channel.id} className="flex items-start gap-2 text-sm">
                  <Checkbox
                    className="mt-0.5"
                    aria-labelledby={nameId}
                    checked={picked.has(channel.id)}
                    disabled={busy || results !== null}
                    onCheckedChange={(checked) => {
                      const nextPicked = new Set(picked)
                      if (checked) nextPicked.add(channel.id)
                      else nextPicked.delete(channel.id)
                      setPicked(nextPicked)
                    }}
                  />
                  <div className="min-w-0 flex-1 break-all">
                    <span id={nameId} className="font-medium text-foreground">
                      {channel.name}
                    </span>{' '}
                    <span className="text-muted-foreground">
                      {CHANNEL_KIND_LABEL[channel.kind]}
                      {channel.kind !== 'webpush'
                        ? `, ${maskNotifyUrl(channel.notify_url)}`
                        : null}
                      {channel.enabled
                        ? null
                        : `, ${t('channelsPage.table.disabled')}`}
                    </span>
                    {result ? (
                      <p
                        className={
                          failed ? 'text-destructive' : 'text-muted-foreground'
                        }
                      >
                        {t(`channelsPage.testAll.state.${result.state}`)}
                        {result.message ? `: ${result.message}` : null}
                      </p>
                    ) : null}
                  </div>
                  {failed && !busy && !switched && live ? (
                    <EditNotificationChannelDialog channel={live} />
                  ) : null}
                </li>
              )
            })}
          </ul>
          {results === null &&
          list.some((c) => PAGER_KINDS.includes(c.kind)) ? (
            <p className="text-sm text-muted-foreground">
              {t('channelsPage.testAll.pagers')}
            </p>
          ) : null}
          {results === null
            ? shared.map((group) => (
                <p key={group[0]?.id} className="text-sm text-muted-foreground">
                  {t('channelsPage.testAll.shared', {
                    names: group.map((c) => c.name).join(', '),
                  })}
                </p>
              ))
            : null}
          {switched ? (
            <p role="alert" className="text-sm text-destructive">
              {t('channelsPage.testAll.switched')}
            </p>
          ) : null}
          {denied ? (
            <p role="alert" className="text-sm text-destructive">
              {t('channelsPage.testAll.denied')}
            </p>
          ) : null}
          <p role="status" className="text-sm text-muted-foreground">
            {busy
              ? t('channelsPage.testAll.progress', {
                  done: results
                    ? results.size - count('waiting') - count('sending')
                    : 0,
                  total: results?.size ?? 0,
                })
              : results
                ? t('channelsPage.testAll.summary', {
                    accepted: count('accepted'),
                    failed: count('failed'),
                    refused: count('refused'),
                    unclear: count('unclear'),
                    notSent: count('notSent'),
                  })
                : null}
          </p>
          <ModalFooter>
            <Button type="button" variant="outline" onClick={close}>
              {t('channelsPage.testAll.close')}
            </Button>
            {results === null ? (
              <Button
                type="button"
                writeAction
                disabled={switched || selected.length === 0}
                onClick={() => {
                  setConfirming(true)
                }}
              >
                {t('channelsPage.testAll.send', { count: selected.length })}
              </Button>
            ) : null}
          </ModalFooter>
        </div>
      </ModalShell>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('channelsPage.testAll.confirmTitle', {
          count: selected.length,
        })}
        description={t('channelsPage.testAll.confirmBody', { names })}
        confirmLabel={t('channelsPage.testAll.send', {
          count: selected.length,
        })}
        focusCancel
        confirmDisabled={switched}
        onConfirm={() => {
          void run()
        }}
      />
      <ConfirmDialog
        open={blocked || (closing && busy)}
        onOpenChange={(open) => {
          if (open) return
          setClosing(false)
          if (blocker.status === 'blocked') blocker.reset()
        }}
        title={t('channelsPage.testAll.leaveTitle')}
        description={t('channelsPage.testAll.leaveBody')}
        confirmLabel={t('channelsPage.testAll.leave')}
        cancelLabel={t('channelsPage.testAll.stay')}
        focusCancel
        onConfirm={() => {
          alive.current = false
          if (blocker.status === 'blocked') blocker.proceed()
          else onClose()
        }}
      />
    </>
  )
}

// ref: 170c20b01843
