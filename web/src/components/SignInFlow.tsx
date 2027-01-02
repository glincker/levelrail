import { sceneState } from './signin/sceneState'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import {
  ArrowRightGlassIcon,
  FingerprintPatternGlassIcon,
  TriangleAlertGlassIcon,
  UserGlassIcon,
} from '@thesvg/ui-react'
import {
  canOfferPasskeySignIn,
  isConditionalPasskeyAvailable,
  useDiscoverablePasskeyLogin,
} from '../queries/passkeys'
import { useQuery } from '@tanstack/react-query'
import { Trans, useTranslation } from 'react-i18next'
import { loginOptionsQueryOptions } from '../queries/signIn'
import { forgetLastUsername, getLastUsername } from '../lib/authStore'
import { LoginForm } from './LoginForm'
import {
  CodeLoginForm,
  NewDeviceApprovalWait,
  TerminalSignIn,
} from './signin/lazyViews'
import { Button } from './ui/button'
import { AuthInput } from './auth/AuthInput'
import { Field, FieldLabel } from './ui/field'
import { Alert, AlertDescription } from './ui/alert'
import {
  isApprovalRequired,
  type ApprovalRequiredResponse,
  type AuthUser,
} from '../queries/auth'
import { classifyPasskeyError } from '../lib/passkeyErrors'
import { passkeyBlock } from '../lib/passkeyHost'
import { ResumedApprovalWait } from './ResumedApprovalWait'
import { SignInOtherWays } from './SignInOtherWays'
import { KeepSignedIn } from './signin/KeepSignedIn'
import { useRememberCookie } from './signin/useRememberCookie'

type Step =
  | { kind: 'username' }
  | { kind: 'password' }
  | { kind: 'code' }
  | { kind: 'terminal' }
  | {
      kind: 'approval'
      id: string
      expiresAt: string
      match: number
    }
  | { kind: 'resume'; id: string }

// A username first, then the password. Passkeys come from autofill and the
// passkey button, so a typed name is never sent to look them up.
export function SignInFlow({
  username,
  onUsernameChange,
  resumeApprovalId,
  initialApproval,
  heading,
  hint,
  providers,
}: {
  username: string
  onUsernameChange: (value: string) => void
  // Set when an OAuth sign-in came back held for new browser approval.
  resumeApprovalId?: string
  // An approval hold handed in by a sign-in started outside this flow.
  initialApproval?: ApprovalRequiredResponse
  // Provider buttons, shown with the entry steps only.
  heading?: ReactNode
  hint?: ReactNode
  providers?: ReactNode
}) {
  const [remembered, setRemembered] = useState(getLastUsername)
  const [step, setStep] = useState<Step>(
    initialApproval
      ? {
          kind: 'approval',
          id: initialApproval.approval_id,
          expiresAt: initialApproval.approval_expires_at,
          match: initialApproval.approval_match,
        }
      : resumeApprovalId
        ? { kind: 'resume', id: resumeApprovalId }
        : { kind: 'username' },
  )
  const discoverable = useDiscoverablePasskeyLogin()
  const conditionalAbort = useRef<AbortController | null>(null)
  const { t } = useTranslation('signIn')
  const { t: tp } = useTranslation('passkeys')
  const options = useQuery(loginOptionsQueryOptions())
  useRememberCookie(options.data?.remember_days ?? 0)
  const block = passkeyBlock(
    options.data,
    window.location.hostname,
    window.isSecureContext !== false,
  )
  // Passkeys are set up, but the address this page is open on cannot use them.
  const wrongAddress =
    window.__LEVELRAIL_DESKTOP__ !== true &&
    (block === 'other_host' || block === 'insecure')
      ? block
      : null
  const offerPasskeys =
    !wrongAddress && canOfferPasskeySignIn(options.data?.passkeys)
  const otherWays = (
    <>
      {providers}
      <SignInOtherWays
        username={username}
        onUseTerminal={() => {
          setStep({ kind: 'terminal' })
        }}
        onUseCode={
          options.data?.code_login
            ? () => {
                setStep({ kind: 'code' })
              }
            : undefined
        }
      />
    </>
  )

  function handleDiscoverableResult(
    result: AuthUser | ApprovalRequiredResponse,
  ) {
    if (isApprovalRequired(result)) {
      setStep({
        kind: 'approval',
        id: result.approval_id,
        expiresAt: result.approval_expires_at,
        match: result.approval_match,
      })
    }
  }

  const onUsernameStep = step.kind === 'username'
  const usernameInput = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const input = usernameInput.current
    // Only when nothing else holds focus, so this never interrupts someone.
    if (input?.value === '' && document.activeElement === document.body) {
      input.focus()
    }
  }, [])

  const { mutate: runDiscoverable } = discoverable
  useEffect(() => {
    if (!onUsernameStep || !offerPasskeys) {
      return
    }
    const controller = new AbortController()
    conditionalAbort.current = controller
    void isConditionalPasskeyAvailable().then((ok) => {
      if (ok && !controller.signal.aborted) {
        runDiscoverable(
          { conditional: true, signal: controller.signal },
          { onSuccess: handleDiscoverableResult },
        )
      }
    })
    return () => {
      controller.abort()
    }
  }, [onUsernameStep, offerPasskeys, runDiscoverable])

  function handlePasskeyButton() {
    conditionalAbort.current?.abort()
    runDiscoverable({}, { onSuccess: handleDiscoverableResult })
  }

  if (step.kind === 'approval' || step.kind === 'resume') {
    const back = () => {
      setStep({ kind: 'username' })
    }
    const useCode = () => {
      setStep({ kind: 'code' })
    }
    const approval =
      step.kind === 'approval' ? (
        <NewDeviceApprovalWait
          approvalId={step.id}
          expiresAt={step.expiresAt}
          matchNumber={step.match}
          onBack={back}
          onUseCode={useCode}
        />
      ) : (
        <ResumedApprovalWait
          approvalId={step.id}
          onBack={back}
          onUseCode={useCode}
        />
      )
    return (
      <div data-step="7" className="contents">
        <div data-anchor className="contents">
          {heading}
        </div>
        {approval}
      </div>
    )
  }

  if (step.kind === 'code') {
    return (
      <CodeLoginForm
        username={username}
        onUsernameChange={onUsernameChange}
        noEmail={options.data?.email_configured === false}
        onApproval={(a) => {
          setStep({
            kind: 'approval',
            id: a.approval_id,
            expiresAt: a.approval_expires_at,
            match: a.approval_match,
          })
        }}
        onUseTerminal={() => {
          setStep({ kind: 'terminal' })
        }}
        onBack={() => {
          setStep({ kind: 'username' })
        }}
      />
    )
  }

  if (step.kind === 'terminal') {
    return (
      <TerminalSignIn
        onBack={() => {
          setStep({ kind: 'username' })
        }}
      />
    )
  }

  function handleContinue() {
    if (username.trim() !== '') {
      setStep({ kind: 'password' })
    }
  }

  function backToUsername() {
    setStep({ kind: 'username' })
  }

  const discoverableError =
    discoverable.isError && !discoverable.variables?.conditional
      ? classifyPasskeyError(discoverable.error)
      : null
  const passkeyOption = (
    <>
      {wrongAddress ? (
        <p className="text-xs text-muted-foreground">
          {tp(`blocked.${wrongAddress}`, {
            rpId: options.data?.passkey_rp_id,
            host: window.location.hostname,
          })}
        </p>
      ) : null}
      {offerPasskeys && !isDismissed(discoverableError) ? (
        <Button
          type="button"
          variant="outline"
          className="h-11 w-full gap-2 rounded-lg! text-sm"
          disabled={
            discoverable.isPending && !discoverable.variables?.conditional
          }
          data-auth-scene={
            discoverable.variables?.conditional && !discoverable.isSuccess
              ? undefined
              : sceneState(discoverable)
          }
          onClick={handlePasskeyButton}
        >
          <FingerprintPatternGlassIcon size="1.4em" />
          {t('passkey.discoverable')}
        </Button>
      ) : null}
      {isDismissed(discoverableError) ? (
        <PasskeyDismissed
          kind={discoverableError}
          onRetry={handlePasskeyButton}
        />
      ) : discoverableError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {tp(`errors.${discoverableError}`)}
            {discoverableError === 'rejected' ? (
              <span className="mt-1 block">{t('passkey.rejectedHint')}</span>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}
    </>
  )

  if (step.kind === 'username') {
    return (
      <div data-step="1" className="space-y-3">
        <div data-anchor className="mb-5 space-y-2">
          {heading}
          {hint}
        </div>
        <form
          className="space-y-3"
          onSubmit={(e) => {
            // Native submit: browsers skip it while an IME composition is active.
            e.preventDefault()
            handleContinue()
          }}
        >
          <Field>
            <div className="flex items-center justify-between">
              <FieldLabel htmlFor="login-username">
                {t('login.username')}
              </FieldLabel>
              {remembered && username === remembered ? (
                <button
                  type="button"
                  className="text-xs text-muted-foreground hover:text-foreground hover:underline"
                  onClick={() => {
                    forgetLastUsername()
                    setRemembered('')
                    onUsernameChange('')
                    usernameInput.current?.focus()
                  }}
                >
                  {t('login.notYou')}
                </button>
              ) : null}
            </div>
            <AuthInput
              ref={usernameInput}
              actions={
                remembered && username === remembered ? (
                  <span
                    aria-hidden="true"
                    className="me-1 grid size-8 place-items-center rounded-full bg-(--glinr-accent-soft) text-xs font-semibold text-(--glinr-accent-fg)"
                  >
                    {Array.from(remembered.trim())[0]?.toUpperCase()}
                  </span>
                ) : null
              }
              id="login-username"
              icon={UserGlassIcon}
              enterKeyHint="next"
              name="username"
              autoComplete={offerPasskeys ? 'username webauthn' : 'username'}
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              value={username}
              onChange={(e) => {
                onUsernameChange(e.target.value)
              }}
            />
          </Field>
          <KeepSignedIn
            days={options.data?.remember_days ?? 0}
            idle={options.data?.remember_idle}
          />
          <Button
            type="submit"
            className="w-full gap-2 disabled:bg-foreground/10 disabled:text-muted-foreground disabled:opacity-100"
            disabled={username.trim() === ''}
          >
            {t('login.continue')}
            <ArrowRightGlassIcon
              aria-hidden="true"
              className="size-4 rtl:rotate-180"
            />
          </Button>
          {passkeyOption}
        </form>
        {otherWays}
      </div>
    )
  }

  return (
    <div data-step="2" className="space-y-3">
      <div data-anchor>{heading}</div>
      <div
        data-anchor
        className="flex items-center gap-3 rounded-lg border border-border bg-card/70 py-1.5 ps-2 pe-1"
      >
        <span
          aria-hidden="true"
          className="grid size-8 shrink-0 place-items-center rounded-full bg-(--glinr-accent-soft) text-xs font-semibold text-(--glinr-accent-fg)"
        >
          {Array.from(username.trim())[0]?.toUpperCase()}
        </span>
        <p className="min-w-0 flex-1 text-sm break-all text-muted-foreground">
          <Trans
            t={t}
            i18nKey="login.signingInAs"
            values={{ name: username.trim() }}
            components={{ name: <span className="text-foreground" /> }}
          />
        </p>
        <Button
          type="button"
          variant="link"
          size="sm"
          className="min-h-8 text-xs text-muted-foreground"
          onClick={backToUsername}
        >
          {t('login.change')}
        </Button>
      </div>
      <LoginForm
        username={username}
        onUsernameChange={onUsernameChange}
        showUsernameField={false}
        onUseCode={() => {
          setStep({ kind: 'code' })
        }}
        onApproval={(a) => {
          setStep({
            kind: 'approval',
            id: a.approval_id,
            expiresAt: a.approval_expires_at,
            match: a.approval_match,
          })
        }}
      />
      {passkeyOption}
      {otherWays}
    </div>
  )
}

type DismissedKind = 'cancelled' | 'timeout'

function isDismissed(kind: string | null): kind is DismissedKind {
  return kind === 'cancelled' || kind === 'timeout'
}

// A closed or timed out prompt is a choice, not a failure.
function PasskeyDismissed({
  kind,
  onRetry,
}: {
  kind: DismissedKind
  onRetry: () => void
}) {
  const { t } = useTranslation('signIn')
  return (
    <div
      role="status"
      className="flex items-center justify-between gap-3 rounded-lg border border-border bg-muted/50 px-3 py-2"
    >
      <p className="text-sm text-muted-foreground">
        {t(`passkey.${kind}`)}
        {kind === 'cancelled' ? (
          <span className="mt-1 block text-xs">
            {t('passkey.noneHere', { host: window.location.hostname })}
          </span>
        ) : null}
      </p>
      <Button type="button" variant="outline" size="sm" onClick={onRetry}>
        {t('passkey.retry')}
      </Button>
    </div>
  )
}
