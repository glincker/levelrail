import { sceneState } from './signin/sceneState'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatWait, useRetryCountdown } from '../lib/formatWait'
import { Link } from '@tanstack/react-router'
import {
  ClockGlassIcon,
  EyeGlassIcon,
  EyeOffGlassIcon,
  LockGlassIcon,
  TriangleAlertGlassIcon,
  UserGlassIcon,
} from '@thesvg/ui-react'
import {
  isApprovalRequired,
  RateLimitError,
  useLogin,
  type ApprovalRequiredResponse,
} from '../queries/auth'
import { NewDeviceApprovalWait } from './signin/lazyViews'
import { Button } from './ui/button'
import { AuthInput, AuthInputAction } from './auth/AuthInput'
import { Field, FieldError, FieldGroup, FieldLabel } from './ui/field'
import { Alert, AlertDescription, AlertTitle } from './ui/alert'
import { TwoFactorVerifyForm } from './TwoFactorVerifyForm'

type LoginFormValues = {
  password: string
}

export function RateLimitAlert({
  secondsRemaining,
  lockSeconds,
}: {
  secondsRemaining: number
  lockSeconds: number
}) {
  const { t } = useTranslation('signIn')
  return (
    <Alert variant="destructive">
      <ClockGlassIcon size="1.4em" />
      <AlertTitle>{t('login.tooMany')}</AlertTitle>
      <AlertDescription>
        <span aria-hidden="true">
          {t('login.tryAgain', { wait: formatWait(secondsRemaining) })}
        </span>
        <span className="sr-only">
          {t('login.tryAgain', { wait: formatWait(lockSeconds) })}
        </span>
      </AlertDescription>
    </Alert>
  )
}

// Username is lifted to LoginScreen so this form and PasskeyLoginButton share one field.
//
// internal/api/auth.go's handleLogin deliberately returns the same
// generic "invalid credentials" message whether the username is unknown
// or the password is wrong, so this form never tries to guess which one
// happened, it just surfaces the server's message as-is. The one status
// code that gets different treatment is 429: ratelimit.go's real
// exponential backoff means the operator needs a concrete "try again in
// Ns" countdown, not a message indistinguishable from a wrong password.
export function LoginForm({
  username,
  onUsernameChange,
  showUsernameField = true,
  onUseCode,
  onApproval,
}: {
  username: string
  onUsernameChange: (value: string) => void
  showUsernameField?: boolean
  onUseCode?: () => void
  // When set, the parent owns the approval screen so nothing else of the
  // sign-in step renders beside it.
  onApproval?: (approval: ApprovalRequiredResponse) => void
}) {
  const { t } = useTranslation('signIn')
  const loginSchema = useMemo(
    () =>
      z.object({
        password: z.string().min(1, t('login.passwordRequired')),
      }),
    [t],
  )
  const login = useLogin()
  const [mfaToken, setMfaToken] = useState<string | null>(null)
  const [mfaSince, setMfaSince] = useState<string | undefined>()
  const [approval, setApproval] = useState<ApprovalRequiredResponse | null>(
    null,
  )
  const [usernameTouched, setUsernameTouched] = useState(false)
  const [visible, setVisible] = useState(false)
  const [capsLock, setCapsLock] = useState(false)
  const { register, handleSubmit, formState, setFocus } =
    useForm<LoginFormValues>({
      resolver: zodResolver(loginSchema),
      defaultValues: { password: '' },
    })
  const usernameMissing = usernameTouched && username.trim() === ''

  // The password step replaces the focused button, so focus would otherwise fall to the body.
  useEffect(() => {
    if (!showUsernameField) {
      setFocus('password')
    }
  }, [showUsernameField, setFocus])

  const wait = useRetryCountdown()
  const { isRateLimited } = wait

  const onSubmit = handleSubmit((values) => {
    setUsernameTouched(true)
    if (username.trim() === '') {
      return
    }
    // Password managers only recognise a field that is masked on submit.
    setVisible(false)
    login.mutate(
      { username: username.trim(), password: values.password },
      {
        // Setting state from a mutation callback (an event handler, not a
        // render effect) is the allowed place to do this: it runs in
        // response to the login attempt actually failing, not as a
        // synchronous side effect of rendering.
        onSuccess: (result) => {
          if ('mfa_required' in result && result.mfa_required) {
            setMfaToken(result.mfa_token)
            setMfaSince(result.mfa_enabled_at)
          } else if (isApprovalRequired(result)) {
            if (onApproval) {
              onApproval(result)
            } else {
              setApproval(result)
            }
          }
        },
        onError: (error) => {
          if (error instanceof RateLimitError) {
            wait.start(error.retryAfterSeconds)
          }
        },
      },
    )
  })

  if (approval) {
    return (
      <NewDeviceApprovalWait
        approvalId={approval.approval_id}
        expiresAt={approval.approval_expires_at}
        matchNumber={approval.approval_match}
        onBack={() => {
          setApproval(null)
        }}
        onUseCode={() => {
          setApproval(null)
          onUseCode?.()
        }}
      />
    )
  }

  if (mfaToken) {
    return (
      <TwoFactorVerifyForm
        mfaToken={mfaToken}
        username={username}
        enabledAt={mfaSince}
        onBack={() => {
          setMfaToken(null)
        }}
      />
    )
  }

  return (
    <form
      data-auth-scene={sceneState(login)}
      onSubmit={(e) => {
        void onSubmit(e)
      }}
      className="space-y-4"
    >
      {showUsernameField ? null : (
        // Password managers need the username in the same form to match and save.
        <input
          className="sr-only"
          type="text"
          name="username"
          autoComplete="username"
          value={username}
          readOnly
          tabIndex={-1}
          aria-hidden="true"
        />
      )}
      <FieldGroup>
        {showUsernameField ? (
          <Field data-invalid={usernameMissing ? true : undefined}>
            <FieldLabel htmlFor="login-username">
              {t('login.username')}
            </FieldLabel>
            <AuthInput
              id="login-username"
              icon={UserGlassIcon}
              name="username"
              autoComplete="username"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              aria-invalid={usernameMissing}
              value={username}
              onChange={(e) => {
                onUsernameChange(e.target.value)
              }}
              onBlur={() => {
                setUsernameTouched(true)
              }}
            />
            <FieldError
              errors={
                usernameMissing
                  ? [{ message: t('login.usernameRequired') }]
                  : []
              }
            />
          </Field>
        ) : null}
        <Field data-invalid={formState.errors.password ? true : undefined}>
          <div className="flex items-center justify-between">
            <FieldLabel htmlFor="login-password">
              {t('login.password')}
            </FieldLabel>
            <Link
              to="/forgot-password"
              className="inline-flex items-center text-xs text-muted-foreground hover:text-foreground min-h-6 max-sm:min-h-10"
            >
              {t('login.forgot')}
            </Link>
          </div>
          <AuthInput
            id="login-password"
            icon={LockGlassIcon}
            type={visible ? 'text' : 'password'}
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            enterKeyHint="go"
            autoComplete="current-password"
            aria-invalid={!!formState.errors.password}
            onKeyUp={(e) => {
              setCapsLock(e.getModifierState('CapsLock'))
            }}
            {...register('password')}
            actions={
              <AuthInputAction
                icon={visible ? EyeOffGlassIcon : EyeGlassIcon}
                label={
                  visible ? t('invite.hidePassword') : t('invite.showPassword')
                }
                onClick={() => {
                  setVisible((v) => !v)
                }}
              />
            }
          />
          {capsLock ? (
            <p role="status" className="text-xs text-muted-foreground">
              {t('login.capsLock')}
            </p>
          ) : null}
          <FieldError errors={[formState.errors.password]} />
        </Field>
      </FieldGroup>

      {isRateLimited ? (
        <RateLimitAlert {...wait} />
      ) : login.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{login.error.message}</AlertDescription>
        </Alert>
      ) : null}

      <Button
        type="submit"
        className="w-full max-sm:h-10"
        disabled={login.isPending || isRateLimited}
      >
        {login.isPending ? t('login.signingIn') : t('login.signIn')}
      </Button>
    </form>
  )
}
