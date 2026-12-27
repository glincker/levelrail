import { sceneState } from './signin/sceneState'
import { useEffect, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Trans, useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  isApprovalRequired,
  isMFARequired,
  useFinishSignIn,
  type ApprovalRequiredResponse,
  type LoginResult,
} from '../queries/auth'
import { redeemLoginCode, requestLoginCode } from '../queries/signIn'
import { useBrand } from '../hooks/useBrand'
import { cliCommand } from '../lib/cliCommand'
import { LOGIN_CODE_LENGTH } from '../lib/loginCode'
import { NO_CODE_HINT_DELAY_MS } from '../lib/signInTimings'
import { LoginCodeInput } from './LoginCodeInput'
import { LockedOutDialog } from './LockedOutDialog'
import { Display } from './ui/typography'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { Field, FieldDescription, FieldLabel } from './ui/field'
import { Alert, AlertDescription } from './ui/alert'
import { TwoFactorVerifyForm } from './TwoFactorVerifyForm'

type Step = 'request' | 'enter'

const CODE_LENGTH = LOGIN_CODE_LENGTH
const INLINE =
  'rounded-sm text-foreground underline underline-offset-4 focus-visible:ring-2 focus-visible:ring-ring'

function formatRemaining(totalSeconds: number): string {
  const m = Math.floor(totalSeconds / 60)
  const sec = totalSeconds % 60
  return `${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}`
}

// Sign in with a one-time code. The server answers the request step the same
// way for every username, so this form never says whether an account exists.
export function CodeLoginForm({
  username,
  onUsernameChange,
  onBack,
  onUseTerminal,
  noEmail = false,
  onApproval,
}: {
  username: string
  onUsernameChange: (value: string) => void
  onBack: () => void
  onUseTerminal: () => void
  noEmail?: boolean
  // A new browser waits for approval, on the same screen as a password sign-in.
  onApproval: (approval: ApprovalRequiredResponse) => void
}) {
  const { t } = useTranslation('signIn')
  const brand = useBrand()
  const finish = useFinishSignIn()
  const [step, setStep] = useState<Step>('request')
  const [code, setCode] = useState('')
  const [mfaToken, setMfaToken] = useState<string | null>(null)
  const [expiresAt, setExpiresAt] = useState<number | null>(null)
  const [now, setNow] = useState(() => Date.now())
  const request = useMutation({
    meta: { errorToast: false },
    mutationFn: requestLoginCode,
  })
  const redeem = useMutation<LoginResult, Error, string>({
    meta: { errorToast: false },
    mutationFn: redeemLoginCode,
    onSuccess: (result) => {
      if (isMFARequired(result)) {
        setMfaToken(result.mfa_token)
        return
      }
      if (isApprovalRequired(result)) {
        onApproval(result)
        return
      }
      if ('username' in result) {
        finish(result.username)
      }
    },
  })

  const [noCodeHint, setNoCodeHint] = useState(false)
  useEffect(() => {
    if (step !== 'enter') {
      return
    }
    const id = window.setTimeout(() => {
      setNoCodeHint(true)
    }, NO_CODE_HINT_DELAY_MS)
    return () => {
      window.clearTimeout(id)
      setNoCodeHint(false)
    }
  }, [step])

  useEffect(() => {
    if (step !== 'enter' || expiresAt === null) {
      return
    }
    const id = window.setInterval(() => {
      setNow(Date.now())
    }, 1000)
    return () => {
      window.clearInterval(id)
    }
  }, [step, expiresAt])

  if (mfaToken) {
    return (
      <TwoFactorVerifyForm
        mfaToken={mfaToken}
        canRemember={false}
        onBack={() => {
          setMfaToken(null)
          setStep('request')
        }}
      />
    )
  }

  const cli = cliCommand(brand, 'auth code')

  if (step === 'request') {
    return (
      <form
        data-step="3"
        data-auth-scene={sceneState(request)}
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (username.trim() === '') {
            return
          }
          request.mutate(username.trim(), {
            onSuccess: (res) => {
              setNow(Date.now())
              setExpiresAt(
                res.expires_in > 0 ? Date.now() + res.expires_in * 1000 : null,
              )
              setStep('enter')
            },
          })
        }}
      >
        <Display as="h1" size="greeting">
          {t('code.requestTitle')}
        </Display>
        <p className="text-sm leading-relaxed text-muted-foreground">
          {t(noEmail ? 'code.requestHintNoEmail' : 'code.requestHint')}
        </p>
        {noEmail ? (
          <p className="text-xs text-muted-foreground">
            <Trans
              t={t}
              i18nKey="code.noSession"
              components={{
                password: (
                  <button type="button" className={INLINE} onClick={onBack} />
                ),
                terminal: (
                  <button
                    type="button"
                    className={INLINE}
                    onClick={onUseTerminal}
                  />
                ),
              }}
            />
          </p>
        ) : null}
        <Field>
          <FieldLabel htmlFor="code-login-username">
            {t('code.username')}
          </FieldLabel>
          <Input
            id="code-login-username"
            name="username"
            autoComplete="username"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            value={username}
            onChange={(e) => onUsernameChange(e.target.value)}
          />
        </Field>
        {request.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{request.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <Button
          type="submit"
          className="w-full"
          disabled={request.isPending || username.trim() === ''}
        >
          {request.isPending ? t('code.sending') : t('code.send')}
        </Button>
        <Button
          type="button"
          variant="link"
          className="w-full text-xs text-muted-foreground"
          onClick={onBack}
        >
          {t('code.usePassword')}
        </Button>
      </form>
    )
  }

  const remaining =
    expiresAt === null
      ? null
      : Math.max(0, Math.floor((expiresAt - now) / 1000))
  const expired = remaining === 0
  const complete = code.length === CODE_LENGTH + 1

  function submit(value: string) {
    if (!expired && value.length === CODE_LENGTH + 1 && !redeem.isPending) {
      redeem.mutate(value)
    }
  }

  return (
    <form
      data-step="4"
      data-auth-scene={sceneState(redeem)}
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        submit(code)
      }}
    >
      <Display as="h1" size="greeting">
        {t('code.enterTitle')}
      </Display>
      {request.data ? (
        <p className="text-sm leading-relaxed text-muted-foreground">
          {request.data.message}
        </p>
      ) : null}
      <Field>
        <FieldLabel htmlFor="code-login-code">{t('code.codeLabel')}</FieldLabel>
        <LoginCodeInput
          value={code}
          pending={redeem.isPending}
          invalid={redeem.isError}
          onChange={(next) => {
            setCode(next)
            if (redeem.isError) {
              redeem.reset()
            }
            if (next.length === CODE_LENGTH + 1 && !expired) {
              submit(next)
            }
          }}
        />
        <FieldDescription>{t('code.where', { cli })}</FieldDescription>
        <p className="text-xs font-medium text-foreground">
          {t('code.neverShare')}
        </p>
        <p
          id="code-login-status"
          role="status"
          aria-live="polite"
          className="text-xs text-muted-foreground tabular-nums"
        >
          {remaining === null
            ? null
            : expired
              ? t('code.expiredHint')
              : t('code.expiresIn', {
                  time: formatRemaining(Math.ceil(remaining / 30) * 30),
                })}
        </p>
      </Field>
      {redeem.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{redeem.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {noCodeHint ? (
        <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
          <p role="status">{t('code.noCodeHint')}</p>
          <LockedOutDialog username={username.trim()} />
        </div>
      ) : null}
      <Button
        type="submit"
        className="w-full"
        disabled={redeem.isPending || !complete || expired}
      >
        {redeem.isPending ? t('code.verifying') : t('code.verify')}
      </Button>
      <Button
        type="button"
        variant="ghost"
        className="w-full"
        onClick={() => {
          setCode('')
          redeem.reset()
          setStep('request')
        }}
      >
        {t('code.resend')}
      </Button>
      <Button
        type="button"
        variant="link"
        className="w-full text-xs text-muted-foreground"
        onClick={onBack}
      >
        {t('code.usePassword')}
      </Button>
    </form>
  )
}
