import { useEffect, useRef, useState, type RefObject } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { copyText } from '@/lib/clipboard'
import { useEmailStatus } from '@/queries/emailSettings'
import { inviteKeys, type CreateInviteResponse } from '@/queries/invites'
import {
  recheckInvite,
  runInvites,
  type InviteList,
  type InviteRow,
} from '../../lib/inviteList'
import { serverUrl, useServerBase } from '../../lib/serverAddress'

export interface InviteBatch {
  role: string
  send: string[]
  members: string[]
  invited: string[]
  rejected: InviteList['rejected']
}

/** Sends a batch of invites and holds the one-time links until they are safe. */
export function InviteResultsModal({
  batch,
  onClose,
  onCreated,
  finalFocus,
}: Readonly<{
  batch: InviteBatch
  onClose: () => void
  onCreated?: (invite: CreateInviteResponse) => void
  finalFocus?: RefObject<HTMLElement | null>
}>) {
  // An older server can answer with a bare path, useless once pasted elsewhere.
  const { base } = useServerBase()
  const { t } = useTranslation('access')
  const queryClient = useQueryClient()
  const email = useEmailStatus()
  const [rows, setRows] = useState<InviteRow[]>(() => [
    ...batch.send.map((e): InviteRow => ({ email: e, state: 'queued' })),
    ...batch.members.map((e): InviteRow => ({ email: e, state: 'member' })),
    ...batch.invited.map((e): InviteRow => ({
      email: e,
      state: 'alreadyInvited',
    })),
  ])
  const [running, setRunning] = useState(batch.send.length > 0)
  const [checking, setChecking] = useState<string>()
  const [copied, setCopied] = useState<ReadonlySet<string>>(new Set())
  const [copyFailed, setCopyFailed] = useState(false)
  const [warned, setWarned] = useState(false)
  const started = useRef(false)
  // Without this window nobody sees the links, so no further invite may be sent.
  const gone = useRef(false)

  function update(row: InviteRow) {
    setRows((prev) => prev.map((r) => (r.email === row.email ? row : r)))
    if (row.invite) {
      onCreated?.(row.invite)
      void queryClient.invalidateQueries({ queryKey: inviteKeys.list() })
    }
  }

  useEffect(() => {
    gone.current = false
    if (!started.current) {
      started.current = true
      void runInvites(batch.send, batch.role, update, () => gone.current).then(
        () => setRunning(false),
      )
    }
    return () => {
      gone.current = true
    }
    // The batch is fixed for the life of this window: it must be sent once.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const links = rows.flatMap((r) =>
    r.invite
      ? [{ email: r.email, href: serverUrl(base, r.invite.link) }]
      : ([] as { email: string; href: string }[]),
  )
  const busy = running || checking !== undefined
  const mailReady = email.data?.configured === true
  const atRisk = links.some((l) => !copied.has(l.href))
  const unsafe = busy || atRisk

  useBlocker({
    // An ended session must still reach sign in.
    shouldBlockFn: ({ next }: { next: { pathname: string } }) => {
      if (next.pathname === '/login') return false
      setWarned(true)
      return true
    },
    disabled: !unsafe,
    enableBeforeUnload: false,
  })
  useEffect(() => {
    if (!unsafe) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => {
      window.removeEventListener('beforeunload', warn)
    }
  }, [unsafe])

  async function copy(text: string, hrefs: string[]) {
    const ok = await copyText(
      text,
      () => {
        setCopied((prev) => new Set([...prev, ...hrefs]))
      },
      { secretFailureTitle: t('inviteMany.copyFailed') },
    )
    setCopyFailed(!ok)
  }

  async function recheck(address: string) {
    setChecking(address)
    const row = await recheckInvite(address, batch.role)
    update(row)
    setChecking(undefined)
  }

  function close() {
    if (busy) return
    if (atRisk) setWarned(true)
    else onClose()
  }

  const done = rows.filter(
    (r) => r.state !== 'queued' && r.state !== 'sending',
  ).length
  const mail = mailReady
    ? 'inviteMany.mail.handedOff'
    : email.data
      ? 'inviteMany.mail.notConfigured'
      : 'inviteMany.mail.unknown'

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) close()
      }}
      size="md"
      title={t('inviteMany.resultsTitle')}
      subtitle={t('inviteMany.roleForAll', { role: batch.role })}
      finalFocus={finalFocus}
      keepOpenOnOutsidePress
    >
      <div className="space-y-3 text-sm">
        <p role="status" className="text-muted-foreground">
          {t('inviteMany.progress', { done, total: rows.length })}
          {running ? ` ${t('inviteMany.keepOpen')}` : ''}
        </p>
        {links.length > 0 ? <p>{t(mail)}</p> : null}
        <ul className="space-y-2">
          {rows.map((r) => {
            const href = r.invite ? serverUrl(base, r.invite.link) : undefined
            return (
              <li key={r.email} className="space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium break-all text-foreground">
                    {r.email}
                  </span>
                  <span
                    className={
                      r.state === 'refused'
                        ? 'text-destructive'
                        : r.state === 'unclear'
                          ? 'text-tone-warning'
                          : 'text-muted-foreground'
                    }
                  >
                    {t(`inviteMany.state.${r.state}`)}
                  </span>
                  {href ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="ml-auto"
                      aria-label={t('inviteMany.copyFor', { email: r.email })}
                      onClick={() => {
                        void copy(href, [href])
                      }}
                    >
                      {t('inviteMany.copy')}
                    </Button>
                  ) : null}
                  {r.state === 'unclear' ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="ml-auto"
                      disabled={busy}
                      onClick={() => {
                        void recheck(r.email)
                      }}
                    >
                      {t('inviteMany.recheck')}
                    </Button>
                  ) : null}
                </div>
                {r.message ? (
                  <p className="text-muted-foreground">{r.message}</p>
                ) : null}
                {href ? (
                  <code className="block font-mono text-xs break-all text-muted-foreground select-all">
                    {href}
                  </code>
                ) : null}
              </li>
            )
          })}
        </ul>
        {batch.rejected.length > 0 ? (
          <ul
            className="text-tone-warning"
            aria-label={t('inviteMany.rejectedLabel')}
          >
            {batch.rejected.map((r, i) => (
              <li key={i} className="break-all">
                {t('inviteMany.rejected', { line: r.line, text: r.text })}
              </li>
            ))}
          </ul>
        ) : null}
        {copyFailed ? (
          <p role="alert" className="text-destructive">
            {t('inviteMany.copyFailed')}
          </p>
        ) : null}
        {warned && unsafe ? (
          <p role="alert" className="text-tone-warning">
            {busy ? t('inviteMany.keepOpen') : t('inviteMany.linksOnce')}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        {warned && atRisk && !busy ? (
          <Button type="button" variant="outline" onClick={onClose}>
            {t('inviteMany.closeAnyway')}
          </Button>
        ) : (
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={close}
          >
            {t('inviteMany.close')}
          </Button>
        )}
        {links.length > 0 ? (
          <Button
            type="button"
            onClick={() => {
              void copy(
                links.map((l) => `${l.email} ${l.href}`).join('\n'),
                links.map((l) => l.href),
              )
            }}
          >
            {t('inviteMany.copyAll')}
          </Button>
        ) : null}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 614427e8dd89
