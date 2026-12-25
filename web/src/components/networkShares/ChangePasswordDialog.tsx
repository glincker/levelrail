import { useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import {
  accountKey,
  changeSharePasswords,
  findShareApps,
  sameUser,
  shareAccounts,
  signInOptions,
  type RunEnd,
  type ShareResult,
  type ShareUses,
} from '../../lib/shareAccounts'
import { networkShareKeys } from '../../queries/networkShares'
import type { NetworkShare } from '../../types/networkShare'

type Phase = 'idle' | 'running' | 'paused' | 'done'

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

const STATE_TONE: Record<ShareResult['state'], string> = {
  running: 'text-muted-foreground',
  changed: 'text-tone-success',
  refused: 'text-tone-danger',
  unclear: 'text-tone-warning',
  skipped: 'text-tone-warning',
}

function ResultText({ result }: Readonly<{ result: ShareResult }>) {
  const { t } = useTranslation('networkShareEdit')
  return (
    <span className={`text-xs ${STATE_TONE[result.state]}`}>
      {t(`change.state.${result.state}`)}
      {result.skipped ? `. ${t(`change.skipped.${result.skipped}`)}` : null}
      {result.message ? `. ${result.message}` : null}
      {result.readBack ? `. ${t(`change.readBack.${result.readBack}`)}` : null}
    </span>
  )
}

function AppList({ found }: Readonly<{ found: ShareUses }>) {
  const { t } = useTranslation('networkShareEdit')
  return (
    <div role="status" className="grid gap-1 text-sm">
      {found.error !== undefined ? (
        <p className="text-tone-warning">
          {t('change.apps.failed', { message: found.error })}
        </p>
      ) : null}
      {found.uses.length > 0 ? (
        <>
          <p>{t('change.apps.title')}</p>
          <ul className="list-disc pl-5">
            {found.uses.map((use) => (
              <li key={use.app} className="break-all">
                {use.app}: {use.shares.join(', ')}
              </li>
            ))}
          </ul>
        </>
      ) : found.error === undefined && found.unchecked.length === 0 ? (
        <p>{t('change.apps.none')}</p>
      ) : null}
      {found.unchecked.length > 0 ? (
        <p className="break-all text-tone-warning">
          {t('change.apps.unchecked', { names: found.unchecked.join(', ') })}
        </p>
      ) : null}
    </div>
  )
}

export default function ChangePasswordDialog({
  shares,
  onClose,
}: Readonly<{ shares: NetworkShare[]; onClose: () => void }>) {
  const { t } = useTranslation('networkShareEdit')
  const id = useId()
  const queryClient = useQueryClient()
  const accounts = shareAccounts(shares)
  const [selected, setSelected] = useState(() => accounts[0]?.key ?? '')
  const [ticks, setTicks] = useState<Record<string, boolean>>({})
  const [password, setPassword] = useState('')
  const [phase, setPhase] = useState<Phase>('idle')
  const [results, setResults] = useState<Record<string, ShareResult>>({})
  const [end, setEnd] = useState<RunEnd | null>(null)
  const [looking, setLooking] = useState(false)
  const [found, setFound] = useState<ShareUses | 'skipped' | null>(null)
  const [askClose, setAskClose] = useState(false)
  // Held only between the start of a run and its end, for the port-only question.
  const secret = useRef('')
  const alive = useRef(true)
  const written = useRef(new Set<string>())

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
      secret.current = ''
    }
  }, [])

  const account = accounts.find((a) => a.key === selected)
  const inProgress = phase === 'running' || phase === 'paused'
  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !inProgress,
    enableBeforeUnload: () => inProgress,
    withResolver: true,
  })

  const cifs = accounts.flatMap((a) => a.shares)
  const rows = [
    ...(account?.shares ?? []),
    ...cifs.filter((s) => accountKey(s) !== account?.key),
  ]
  // Another user's share can never take this account's password.
  const first = account?.shares[0]
  const allowed = (share: NetworkShare) =>
    first !== undefined && sameUser(share, first)
  const ticked = (share: NetworkShare) =>
    allowed(share) && (ticks[share.id] ?? accountKey(share) === account?.key)
  const chosen = rows.filter(ticked)
  const saved = rows.find((s) => results[s.id]?.state === 'changed')
  const savedNote = saved ? t('change.alreadySaved', { name: saved.name }) : ''

  function reset() {
    secret.current = ''
    setPassword('')
    setResults({})
    setEnd(null)
    setFound(null)
  }

  async function run(targets: NetworkShare[], verify: boolean) {
    setPhase('running')
    const done = await changeSharePasswords(targets, secret.current, {
      verify,
      alive: () => alive.current,
      onResult: (shareId, result) => {
        if (result.state === 'changed' || result.state === 'unclear') {
          written.current.add(shareId)
        }
        setResults((r) => ({ ...r, [shareId]: result }))
      },
    })
    void queryClient.invalidateQueries({ queryKey: networkShareKeys.list() })
    if (!alive.current) return
    setEnd(done)
    if (done.stop === 'port_only' && done.remaining.length > 0) {
      setPhase('paused')
      return
    }
    secret.current = ''
    setPhase('done')
    if (written.current.size === 0) return
    // Without a session or under a rate limit every app read would fail too.
    if (done.stop === 'signed_out' || done.stop === 'rate_limited') {
      setFound('skipped')
      return
    }
    setLooking(true)
    const uses = await findShareApps([...written.current], () => alive.current)
    if (!alive.current) return
    setFound(uses)
    setLooking(false)
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    if (!password || chosen.length === 0 || inProgress || looking) return
    reset()
    written.current = new Set()
    secret.current = password
    void run(chosen, true)
  }

  function close() {
    if (inProgress) {
      setAskClose(true)
      return
    }
    reset()
    onClose()
  }

  function stopRun() {
    alive.current = false
    secret.current = ''
    if (blocker.status === 'blocked') {
      blocker.proceed()
      return
    }
    setAskClose(false)
    void queryClient.invalidateQueries({ queryKey: networkShareKeys.list() })
    onClose()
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
        title={t('change.title')}
        subtitle={t('change.subtitle')}
        focusBody
      >
        <form onSubmit={submit} className="grid gap-3">
          <div className="grid gap-1.5">
            <Label htmlFor={`${id}-account`}>{t('change.account')}</Label>
            <NativeSelect
              id={`${id}-account`}
              value={account?.key ?? ''}
              disabled={inProgress || looking}
              onChange={(event) => {
                reset()
                setTicks({})
                setPhase('idle')
                setSelected(event.target.value)
              }}
            >
              {account ? null : <option value="">{t('change.choose')}</option>}
              {accounts.map((a) => (
                <option key={a.key} value={a.key}>
                  {[
                    t('change.accountOption', {
                      username: a.username,
                      host: a.host,
                      count: a.shares.length,
                    }),
                    a.options,
                  ]
                    .filter(Boolean)
                    .join(' ')}
                </option>
              ))}
            </NativeSelect>
            <p className="text-xs text-muted-foreground">
              {t('change.grouping')}
            </p>
          </div>

          <ul
            aria-label={t('change.list')}
            aria-live="polite"
            className="grid max-h-56 gap-1.5 overflow-y-auto"
          >
            {rows.map((share) => {
              const result = results[share.id]
              const options = signInOptions(share)
              return (
                <li key={share.id} className="grid gap-0.5">
                  <label className="flex items-center gap-2 text-sm">
                    <Checkbox
                      checked={ticked(share)}
                      disabled={!allowed(share) || inProgress || looking}
                      onCheckedChange={(checked) => {
                        setTicks((all) => ({ ...all, [share.id]: checked }))
                      }}
                    />
                    <span className="min-w-0 break-all">
                      {share.name}
                      <span className="ml-2 font-mono text-xs text-muted-foreground">
                        {share.username}@{share.host}
                        {share.remote_path}
                        {options ? ` ${options}` : null}
                      </span>
                    </span>
                  </label>
                  {result ? <ResultText result={result} /> : null}
                </li>
              )
            })}
          </ul>

          <ul className="list-disc space-y-1 pl-5 text-sm text-muted-foreground">
            <li>{t('change.noUndo')}</li>
            <li>{t('change.restart')}</li>
          </ul>

          {inProgress ? null : (
            <div className="grid gap-1.5">
              <Label htmlFor={`${id}-password`}>{t('change.password')}</Label>
              <Input
                id={`${id}-password`}
                type="password"
                value={password}
                autoComplete="new-password"
                spellCheck={false}
                disabled={looking}
                className="font-mono"
                onChange={(event) => {
                  setPassword(event.target.value)
                }}
              />
            </div>
          )}

          {end?.tested ? (
            <p role="status" className="text-sm text-tone-success">
              {t('change.tested', { name: end.tested })}
            </p>
          ) : null}
          {phase === 'paused' ? (
            <Alert variant="warning">
              {t('change.portOnly', { name: end?.name })}
            </Alert>
          ) : null}
          {phase === 'done' && end?.stop ? (
            <Alert variant="danger">
              <p className="break-words">
                {t(`change.stop.${end.stop}`, { name: end.name })}
                {end.message ? ` ${end.message}` : null}
              </p>
              {savedNote ? <p className="break-words">{savedNote}</p> : null}
            </Alert>
          ) : null}
          {looking ? (
            <p role="status" className="text-sm text-muted-foreground">
              {t('change.apps.checking')}
            </p>
          ) : null}
          {found === 'skipped' ? (
            <p role="status" className="text-sm text-tone-warning">
              {t('change.apps.skipped')}
            </p>
          ) : found ? (
            <AppList found={found} />
          ) : null}

          <ModalFooter
            status={phase === 'running' ? t('change.running') : null}
          >
            <Button type="button" variant="ghost" onClick={close}>
              {t('change.close')}
            </Button>
            {phase === 'paused' ? (
              <Button
                type="button"
                onClick={() => {
                  if (end) void run(end.remaining, false)
                }}
              >
                {t('change.continue')}
              </Button>
            ) : (
              <Button
                type="submit"
                disabled={
                  !password || chosen.length === 0 || inProgress || looking
                }
              >
                {t('change.submit', { count: chosen.length })}
              </Button>
            )}
          </ModalFooter>
        </form>
      </ModalShell>
      <ConfirmDialog
        open={askClose || blocker.status === 'blocked'}
        onOpenChange={(open) => {
          if (open) return
          setAskClose(false)
          if (blocker.status === 'blocked') blocker.reset()
        }}
        title={t('change.leaveTitle')}
        description={[t('change.leaveBody'), savedNote]
          .filter(Boolean)
          .join(' ')}
        confirmLabel={t('change.leave')}
        cancelLabel={t('change.stay')}
        onConfirm={stopRun}
      />
    </>
  )
}

// ref: 13cfc527e9de
