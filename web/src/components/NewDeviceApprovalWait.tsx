import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CountdownGlassIcon,
  ShieldCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useFinishSignIn } from '../queries/auth'
import { useQuery } from '@tanstack/react-query'
import {
  approvalPollDelay,
  isTransientPollError,
  loginOptionsQueryOptions,
  pollLoginApproval,
  type ApprovalPollStatus,
} from '../queries/signIn'
import { useBrand } from '../hooks/useBrand'
import {
  clientLongName,
  isContainerInstall,
  recoveryCommand,
} from '../lib/cliCommand'
import { ContainerNameHint } from './ContainerNameHint'
import { Button } from './ui/button'
import { TwoFactorVerifyForm } from './TwoFactorVerifyForm'
import { CopyLine } from './LockedOutDialog'
import { Alert, AlertDescription } from './ui/alert'

// Shown after a correct password from a new browser: polls until another
// session approves or denies it. The poll is bound to this browser's cookie.
export function NewDeviceApprovalWait({
  approvalId,
  expiresAt,
  matchNumber,
  onBack,
  onUseCode,
}: {
  approvalId: string
  expiresAt: string
  matchNumber: number
  onBack: () => void
  onUseCode: () => void
}) {
  const { t } = useTranslation('signIn')
  const brand = useBrand()
  const finish = useFinishSignIn()
  // A new callback identity must not restart the poll and drop its backoff.
  const finishRef = useRef(finish)
  useEffect(() => {
    finishRef.current = finish
  }, [finish])
  const options = useQuery(loginOptionsQueryOptions())
  const localVM = options.data?.local_vm === true
  const installKind = options.data?.install_kind
  const command = recoveryCommand(
    brand,
    `approve-signin ${approvalId} --match ${matchNumber}`,
    localVM,
    installKind,
  )
  const [status, setStatus] = useState<ApprovalPollStatus>('pending')
  const [mfaToken, setMfaToken] = useState<string | null>(null)
  const [reconnecting, setReconnecting] = useState(false)
  const [now, setNow] = useState(() => Date.now())
  const [totalSeconds] = useState(() =>
    Math.max(
      1,
      Math.floor((new Date(expiresAt).getTime() - Date.now()) / 1000),
    ),
  )

  useEffect(() => {
    const id = window.setInterval(() => {
      setNow(Date.now())
    }, 1000)
    return () => {
      window.clearInterval(id)
    }
  }, [])

  useEffect(() => {
    if (status !== 'pending') {
      return
    }
    let stopped = false
    let failures = 0
    let timer = 0
    const deadline = new Date(expiresAt).getTime()
    const schedule = (delay: number) => {
      timer = window.setTimeout(poll, delay)
    }
    const poll = () => {
      pollLoginApproval()
        .then((res) => {
          if (stopped) return
          failures = 0
          setReconnecting(false)
          if (res.status === 'approved' && res.mfa_required && res.mfa_token) {
            setMfaToken(res.mfa_token)
          } else if (res.status === 'approved' && res.username) {
            finishRef.current(res.username)
          }
          setStatus(res.status)
          if (res.status === 'pending' && Date.now() < deadline) {
            schedule(approvalPollDelay(0))
          }
        })
        .catch((error: unknown) => {
          if (stopped) return
          if (!isTransientPollError(error)) {
            setStatus('expired')
            return
          }
          failures += 1
          setReconnecting(true)
          if (Date.now() < deadline) {
            schedule(approvalPollDelay(failures, error))
          }
        })
    }
    schedule(approvalPollDelay(0))
    return () => {
      stopped = true
      window.clearTimeout(timer)
    }
  }, [status, expiresAt])

  if (mfaToken) {
    return <TwoFactorVerifyForm mfaToken={mfaToken} onBack={onBack} />
  }

  const remaining = Math.max(
    0,
    Math.floor((new Date(expiresAt).getTime() - now) / 1000),
  )
  const effective: ApprovalPollStatus =
    status === 'pending' && remaining === 0 ? 'expired' : status
  const announced = Math.ceil(remaining / 30) * 30
  return (
    <div className="space-y-4">
      {effective === 'pending' || effective === 'approved' ? (
        <section
          aria-labelledby="approval-title"
          className="space-y-3 rounded-lg border border-border bg-card p-4 text-center"
        >
          <span className="mx-auto flex size-10 items-center justify-center rounded-full bg-emerald-500/10 text-emerald-500">
            <ShieldCheckGlassIcon
              className="size-6 text-tone-success"
              aria-hidden="true"
            />
          </span>
          <h2 id="approval-title" className="text-sm font-medium">
            {t('approval.waitingTitle')}
          </h2>
          <p className="text-sm text-muted-foreground">
            {/* The server names a code sign-in's approval la_code_. */}
            {t(
              approvalId.startsWith('la_code_')
                ? 'approval.codeHint'
                : 'approval.waitingHint',
            )}
          </p>
          {matchNumber > 0 ? (
            <div>
              <p className="text-xs text-muted-foreground">
                {t('approval.matchLabel')}
              </p>
              <p
                className="font-mono text-4xl font-semibold tracking-widest text-foreground tabular-nums"
                data-testid="approval-match"
                aria-label={t('approval.matchAria', { number: matchNumber })}
              >
                {matchNumber}
              </p>
            </div>
          ) : null}
          <p className="flex items-center justify-center gap-1.5 text-sm text-muted-foreground">
            <CountdownGlassIcon className="size-5" aria-hidden="true" />
            <span aria-hidden="true" data-testid="approval-countdown">
              {t('approval.countdown', { time: formatRemaining(remaining) })}
            </span>
          </p>
          <progress
            aria-hidden="true"
            value={remaining}
            max={totalSeconds}
            className="mx-auto block h-1 w-full max-w-48 overflow-hidden rounded-full [&::-moz-progress-bar]:bg-emerald-500 [&::-webkit-progress-bar]:bg-muted [&::-webkit-progress-value]:bg-emerald-500"
          />
          <p className="sr-only" role="status" aria-live="polite">
            {t('approval.countdown', { time: formatRemaining(announced) })}
          </p>
        </section>
      ) : (
        <ApprovalEnded denied={effective === 'denied'} onStartAgain={onBack} />
      )}
      {effective === 'pending' && reconnecting ? <Reconnecting /> : null}
      {effective === 'pending' && matchNumber > 0 ? (
        <section
          aria-labelledby="approval-server"
          className="space-y-2 rounded-lg border border-border bg-card p-3"
        >
          <h3 id="approval-server" className="text-sm font-medium">
            {t('approval.serverTitle')}
          </h3>
          <CopyLine value={command} />
          {isContainerInstall(installKind) ? (
            <ContainerNameHint kind={installKind} />
          ) : null}
          <p className="text-xs text-muted-foreground">
            {localVM
              ? t('approval.vmNote', {
                  command: `${clientLongName(brand)} vm shell`,
                })
              : t('approval.serverNote')}
          </p>
        </section>
      ) : null}
      {effective === 'pending' ? (
        <>
          {options.data?.code_login === false ? null : (
            <Button
              type="button"
              variant="outline"
              className="w-full"
              onClick={onUseCode}
            >
              {t('code.useCode')}
            </Button>
          )}
          <Button
            type="button"
            variant="link"
            className="w-full text-xs text-muted-foreground"
            onClick={onBack}
          >
            {t('approval.back')}
          </Button>
        </>
      ) : null}
    </div>
  )
}

export function Reconnecting() {
  const { t } = useTranslation('signIn')
  return (
    <p role="status" className="text-center text-xs text-muted-foreground">
      {t('approval.reconnecting')}
    </p>
  )
}

// Expiry is expected and calm; only a denial is an error.
export function ApprovalEnded({
  denied,
  onStartAgain,
}: {
  denied: boolean
  onStartAgain: () => void
}) {
  const { t } = useTranslation('signIn')
  return (
    <div className="space-y-3">
      <Alert
        role={denied ? 'alert' : 'status'}
        variant={denied ? 'destructive' : 'default'}
      >
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
        <AlertDescription>
          {denied ? t('approval.denied') : t('approval.expired')}
        </AlertDescription>
      </Alert>
      <Button type="button" className="w-full" onClick={onStartAgain}>
        {t('approval.startAgain')}
      </Button>
    </div>
  )
}

function formatRemaining(totalSeconds: number): string {
  const m = Math.floor(totalSeconds / 60)
  const sec = totalSeconds % 60
  return `${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}`
}
