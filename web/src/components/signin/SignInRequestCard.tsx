import { copyText } from '@/lib/clipboard'
import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  CircleXGlassIcon,
  CopyGlassIcon,
  CountdownGlassIcon,
  FingerprintPatternGlassIcon,
  InfoGlassIcon,
  LockGlassIcon,
  ShieldAlertGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter } from '@/components/ui/modal-shell'
import { cn } from '@/lib/utils'
import { ApiError } from '../../lib/apiError'
import { ipScope, isValidMatch, secondsLeft } from '../../lib/signInRequest'
import { useStepUpOptions } from '../../queries/envProtection'
import { passkeyUse } from '../../queries/passkeys'
import {
  useDecideApproval,
  type SignInApprovalRequest,
} from '../../queries/signIn'
import { DecisionExit, DecisionMark } from './SignInDecision'
import { MatchDigits } from './MatchDigits'
import { SignInRequestFacts } from './SignInRequestFacts'
import { deviceTitle, useNow } from './signInRequestHooks'

type Outcome = 'approved' | 'denied' | 'handled' | 'expired' | 'failed'

const GONE_STATUSES = new Set([404, 409, 410])

function Result({
  tone,
  icon,
  title,
  children,
}: {
  tone: 'success' | 'neutral' | 'danger'
  icon: ReactNode
  title: string
  children?: ReactNode
}) {
  return (
    <div
      role="status"
      className={cn(
        'flex items-start gap-3 rounded-lg border p-3 text-sm',
        tone === 'success' &&
          'border-tone-success-border bg-tone-success-soft text-tone-success',
        tone === 'danger' &&
          'border-tone-danger-border bg-tone-danger-soft text-tone-danger',
        tone === 'neutral' && 'border-border bg-muted text-foreground',
      )}
    >
      <span aria-hidden="true" className="mt-0.5 shrink-0">
        {icon}
      </span>
      <div className="min-w-0 space-y-1">
        <p className="font-medium">{title}</p>
        {children}
      </div>
    </div>
  )
}

function RequestDetails({ id }: { id: string }) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  const [open, setOpen] = useState(false)
  return (
    <div className="text-xs text-muted-foreground">
      <button
        type="button"
        aria-expanded={open}
        className="inline-flex items-center gap-1 rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring"
        onClick={() => setOpen((v) => !v)}
      >
        <ChevronDownGlassIcon
          aria-hidden="true"
          className={cn('size-4.5 transition-transform', open && 'rotate-180')}
        />
        {t('request.details')}
      </button>
      {open ? (
        <div className="mt-1 flex items-center gap-2">
          <code className="font-mono">{id}</code>
          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            aria-label={t('request.copyId')}
            onClick={() => {
              void copyText(id, undefined, { title: t('request.copied') })
            }}
          >
            <CopyGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        </div>
      ) : null}
    </div>
  )
}

// Shown on its own page and settings card, and inside the review modal, where
// the title and the footer buttons belong to the modal.
export function SignInRequestCard({
  request,
  gone = false,
  inModal = false,
  onDone,
}: {
  request: SignInApprovalRequest
  gone?: boolean
  inModal?: boolean
  onDone?: () => void
}) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  const decide = useDecideApproval()
  const [outcome, setOutcome] = useState<Outcome | null>(null)
  const [error, setError] = useState('')
  const [value, setValue] = useState('')
  const [byPassword, setByPassword] = useState(false)
  const [password, setPassword] = useState('')
  const [totp, setTotp] = useState('')
  // Only offers more ways to prove it is you; nothing is ever approved for being local.
  const local = ipScope(request.requester_ip) === 'this-computer'
  const now = useNow(outcome === null && !gone)
  const left = secondsLeft(request.expires_at, now)
  const device = deviceTitle(request, t)

  // The refetch drops the request before our own decision resolves.
  const goneState = decide.isPending ? null : error ? 'failed' : 'handled'
  const state: Outcome | null =
    outcome ?? (gone ? goneState : left === 0 ? 'expired' : null)

  const stepUp = useStepUpOptions(local && state === null)
  const passkey = stepUp.data?.methods.includes('passkey')
    ? passkeyUse()
    : 'unsupported'

  const act = (
    how:
      | { approve: false }
      | { approve: true; match: number }
      | { approve: true; password: string; code: string }
      | { approve: true; passkey: true },
  ) => {
    setError('')
    decide.mutate(
      { id: request.id, ...how },
      {
        onSuccess: () => {
          setOutcome(how.approve ? 'approved' : 'denied')
        },
        onError: (err) => {
          if (err instanceof ApiError && GONE_STATUSES.has(err.status)) {
            setOutcome('handled')
            return
          }
          // The browser reports a closed or timed out passkey prompt this way.
          setError(
            err.name === 'NotAllowedError'
              ? t('passkey.cancelled')
              : err.message || t('requests.actionFailed'),
          )
          setValue('')
          setPassword('')
        },
      },
    )
  }

  const result = (() => {
    switch (state) {
      case 'approved':
        return (
          <Result
            tone="success"
            icon={<DecisionMark approved />}
            title={t('request.approvedTitle', { device })}
          >
            {inModal ? null : <p>{t('request.approvedBody')}</p>}
          </Result>
        )
      case 'denied':
        return (
          <Result
            tone="neutral"
            icon={<CircleXGlassIcon className="size-6 text-tone-danger" />}
            title={t('request.deniedTitle')}
          >
            <Link
              to="/security"
              className="underline underline-offset-2"
              onClick={onDone}
            >
              {t('request.reviewSecurity')}
            </Link>
          </Result>
        )
      case 'expired':
        return (
          <Result
            tone="neutral"
            icon={<CountdownGlassIcon className="size-6" />}
            title={t('request.expiredTitle')}
          >
            <p>{t('request.expiredBody')}</p>
          </Result>
        )
      case 'handled':
        return (
          <Result
            tone="neutral"
            icon={<InfoGlassIcon className="size-6 text-tone-info" />}
            title={t('request.handledTitle')}
          >
            <p>{t('request.handledBody')}</p>
          </Result>
        )
      case 'failed':
        return (
          <Result
            tone="danger"
            icon={<ShieldAlertGlassIcon className="size-6 text-tone-warning" />}
            title={t('request.failedTitle')}
          >
            <p>{error}</p>
          </Result>
        )
      default:
        return null
    }
  })()

  const busy = decide.isPending
  const ready = byPassword ? password !== '' : isValidMatch(value)
  const errorId = `signin-err-${request.id}`

  const proof = byPassword ? (
    <div className="max-w-sm space-y-1.5">
      <label
        htmlFor={`signin-pw-${request.id}`}
        className="text-sm font-medium"
      >
        {t('request.passwordLabel')}
      </label>
      <Input
        id={`signin-pw-${request.id}`}
        type="password"
        autoFocus
        autoComplete="current-password"
        value={password}
        aria-invalid={error !== '' ? true : undefined}
        aria-describedby={error ? errorId : undefined}
        onChange={(e) => {
          setPassword(e.target.value)
          setError('')
        }}
      />
      {/authenticator/i.test(error) || totp !== '' ? (
        <>
          <label
            htmlFor={`signin-totp-${request.id}`}
            className="text-sm font-medium"
          >
            {t('request.codeLabel')}
          </label>
          <Input
            id={`signin-totp-${request.id}`}
            inputMode="numeric"
            autoComplete="one-time-code"
            value={totp}
            onChange={(e) => {
              setTotp(e.target.value)
            }}
          />
        </>
      ) : null}
      <p className="text-xs text-muted-foreground">
        {t('request.passwordNote')}
      </p>
    </div>
  ) : (
    <p className="text-sm font-medium">{t('request.numberPrompt')}</p>
  )

  const form = (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (busy || !ready) return
        act(
          byPassword
            ? { approve: true, password, code: totp }
            : { approve: true, match: Number(value) },
        )
      }}
    >
      {inModal ? null : (
        <p className="text-xs text-muted-foreground">{t('request.risk')}</p>
      )}
      {proof}
      <div className="flex flex-wrap items-center gap-2">
        {byPassword ? null : (
          <MatchDigits
            value={value}
            onChange={(next) => {
              setValue(next)
              setError('')
            }}
            invalid={error !== ''}
            describedBy={error ? errorId : undefined}
          />
        )}
        {local ? (
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={() => {
              setByPassword((v) => !v)
              setError('')
            }}
          >
            {byPassword ? null : (
              <LockGlassIcon size="1.4em" aria-hidden="true" />
            )}
            {byPassword ? t('request.useNumber') : t('request.usePassword')}
          </Button>
        ) : null}
        {passkey === 'ready' ? (
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={() => act({ approve: true, passkey: true })}
          >
            <FingerprintPatternGlassIcon size="1.4em" aria-hidden="true" />
            {t('request.usePasskey')}
          </Button>
        ) : null}
      </div>
      {passkey === 'needs-domain' ? (
        <p className="text-xs text-muted-foreground">
          {t('request.passkeyNeedsDomain')}
        </p>
      ) : null}
      {error ? (
        <p id={errorId} role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
      <ModalFooter>
        <Button
          type="button"
          variant="secondary"
          disabled={busy}
          onClick={() => act({ approve: false })}
        >
          {t('requests.deny')}
        </Button>
        <Button type="submit" disabled={busy || !ready}>
          {t('requests.approve')}
        </Button>
        {inModal ? null : (
          <button
            type="button"
            className="rounded-sm text-sm text-muted-foreground underline underline-offset-2 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring sm:ml-auto"
            disabled={busy}
            onClick={() => act({ approve: false })}
          >
            {t('request.notMe')}
          </button>
        )}
      </ModalFooter>
    </form>
  )

  const content = (
    <>
      <SignInRequestFacts request={request} now={now} />
      {result ?? form}
      <RequestDetails id={request.id} />
    </>
  )

  if (inModal) {
    // An approval confirms itself and closes; other results wait to be read.
    return (
      <DecisionExit
        decided={outcome === 'approved'}
        onDone={() => onDone?.()}
        className="space-y-3"
      >
        {content}
      </DecisionExit>
    )
  }
  return (
    <article
      aria-label={t('request.cardLabel', { device })}
      className="relative space-y-3 rounded-xl bg-linear-to-b from-card to-muted/50 p-4 text-card-foreground shadow-card ring-1 ring-foreground/10"
    >
      <header className="flex items-center gap-2.5">
        <span
          aria-hidden="true"
          className="grid size-7 shrink-0 place-items-center"
        >
          <ShieldCheckGlassIcon className="size-6 text-tone-warning" />
        </span>
        <div className="min-w-0">
          <h3 className="text-sm leading-tight font-semibold">
            {t('request.headline')}
          </h3>
          <p className="text-xs leading-tight text-muted-foreground">
            {t('request.subtitle')}
          </p>
        </div>
      </header>
      {content}
    </article>
  )
}
