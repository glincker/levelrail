import { useEffect, useRef, useState, type ReactNode } from 'react'
import {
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
import { LoginForm } from './LoginForm'
import { CodeLoginForm } from './CodeLoginForm'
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
import { NewDeviceApprovalWait } from './NewDeviceApprovalWait'
import { ResumedApprovalWait } from './ResumedApprovalWait'
import { SignInOtherWays } from './SignInOtherWays'
import { KeepSignedIn } from './signin/KeepSignedIn'

type Step =
  | { kind: 'username' }
  | { kind: 'password' }
  | { kind: 'code' }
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
  providers,
}: {
  username: string
  onUsernameChange: (value: string) => void
  // Set when an OAuth sign-in came back held for new browser approval.
  resumeApprovalId?: string
  // An approval hold handed in by a sign-in started outside this flow.
  initialApproval?: ApprovalRequiredResponse
  // Provider buttons, shown with the entry steps only.
  providers?: ReactNode
}) {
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
  const offerPasskeys = canOfferPasskeySignIn(options.data?.passkeys)
  const otherWays = (
    <>
      {providers}
      <SignInOtherWays
        username={username}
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
    return step.kind === 'approval' ? (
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
      {offerPasskeys && !isDismissed(discoverableError) ? (
        <Button
          type="button"
          variant="outline"
          className="w-full"
          disabled={
            discoverable.isPending && !discoverable.variables?.conditional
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
          </AlertDescription>
        </Alert>
      ) : null}
    </>
  )

  if (step.kind === 'username') {
    return (
      <div className="space-y-3">
        <form
          className="space-y-4"
          onSubmit={(e) => {
            // Native submit: browsers skip it while an IME composition is active.
            e.preventDefault()
            handleContinue()
          }}
        >
          <Field>
            <FieldLabel htmlFor="login-username">
              {t('login.username')}
            </FieldLabel>
            <AuthInput
              ref={usernameInput}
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
          <KeepSignedIn days={options.data?.remember_days ?? 0} />
          <Button
            type="submit"
            className="w-full disabled:bg-muted disabled:text-muted-foreground disabled:opacity-100"
            disabled={username.trim() === ''}
          >
            {t('login.continue')}
          </Button>
          {passkeyOption}
        </form>
        {otherWays}
      </div>
    )
  }

  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">
        <Trans
          t={t}
          i18nKey="login.signingInAs"
          values={{ name: username.trim() }}
          components={{ name: <span className="text-foreground" /> }}
        />
      </p>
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
      <Button
        type="button"
        variant="link"
        className="min-h-6 w-full text-xs text-muted-foreground"
        onClick={backToUsername}
      >
        {t('login.notYou')}
      </Button>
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
      <p className="text-sm text-muted-foreground">{t(`passkey.${kind}`)}</p>
      <Button type="button" variant="outline" size="sm" onClick={onRetry}>
        {t('passkey.retry')}
      </Button>
    </div>
  )
}
