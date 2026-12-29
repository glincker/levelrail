import { sceneState } from './signin/sceneState'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { useEffect, useMemo, useState } from 'react'
import {
  ArrowLeftGlassIcon,
  ClockGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { RateLimitError, useVerifyTwoFactor } from '../queries/auth'
import { formatWait } from '../lib/formatWait'
import { formatDay } from '../lib/dateFormat'
import { LockedOutDialog } from './LockedOutDialog'
import { loginOptionsQueryOptions } from '../queries/signIn'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { Checkbox } from './ui/checkbox'
import { Field, FieldError, FieldGroup, FieldLabel } from './ui/field'
import { Alert, AlertDescription } from './ui/alert'

interface TwoFactorVerifyFormProps {
  mfaToken: string
  onBack: () => void
  // False for a code sign-in, which never remembers the browser.
  canRemember?: boolean
  username?: string
  // When the authenticator was set up, known only after a password.
  enabledAt?: string
}

// Step two of login for an account with TOTP on. The browser is remembered
// only when the box is ticked, never by default.
export function TwoFactorVerifyForm({
  mfaToken,
  onBack,
  canRemember = true,
  username,
  enabledAt,
}: TwoFactorVerifyFormProps) {
  const { t } = useTranslation('signIn')
  const verify = useVerifyTwoFactor()
  const options = useQuery(loginOptionsQueryOptions())
  const [useRecoveryCode, setUseRecoveryCode] = useState(false)
  const [remember, setRemember] = useState(false)
  const codeSchema = useMemo(
    () =>
      z.object({ code: z.string().trim().min(1, t('twoFactor.codeRequired')) }),
    [t],
  )
  const { register, handleSubmit, formState, reset } = useForm<{
    code: string
  }>({
    resolver: zodResolver(codeSchema),
    defaultValues: { code: '' },
  })

  const [secondsRemaining, setSecondsRemaining] = useState(0)
  // Announced once: a ticking live region would interrupt a screen reader every second.
  const [lockSeconds, setLockSeconds] = useState(0)
  const isRateLimited = secondsRemaining > 0

  useEffect(() => {
    if (!isRateLimited) {
      return
    }
    const id = window.setInterval(() => {
      setSecondsRemaining((s) => Math.max(0, s - 1))
    }, 1000)
    return () => {
      window.clearInterval(id)
    }
  }, [isRateLimited])

  const onSubmit = handleSubmit((values) => {
    verify.mutate(
      useRecoveryCode
        ? { mfaToken, recoveryCode: values.code, rememberDevice: remember }
        : { mfaToken, code: values.code, rememberDevice: remember },
      {
        onError: (error) => {
          if (error instanceof RateLimitError) {
            setSecondsRemaining(error.retryAfterSeconds)
            setLockSeconds(error.retryAfterSeconds)
          }
        },
      },
    )
  })

  function toggleMode() {
    setUseRecoveryCode((v) => !v)
    reset({ code: '' })
    verify.reset()
  }

  const days = options.data?.trusted_device_days ?? 0

  return (
    <form
      data-step="6"
      data-auth-scene={sceneState(verify)}
      onSubmit={(e) => {
        void onSubmit(e)
      }}
      className="mt-4 space-y-4"
    >
      <p className="text-sm text-muted-foreground">
        {enabledAt
          ? t('twoFactor.onSince', { date: formatDay(enabledAt) })
          : t('twoFactor.on')}
      </p>
      <FieldGroup>
        <Field data-invalid={formState.errors.code ? true : undefined}>
          <FieldLabel htmlFor="mfa-code">
            {useRecoveryCode
              ? t('twoFactor.recoveryLabel')
              : t('twoFactor.codeLabel')}
          </FieldLabel>
          <Input
            id="mfa-code"
            autoComplete="one-time-code"
            inputMode={useRecoveryCode ? 'text' : 'numeric'}
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            autoFocus
            placeholder={
              useRecoveryCode
                ? t('twoFactor.recoveryPlaceholder')
                : t('twoFactor.codePlaceholder')
            }
            aria-invalid={!!formState.errors.code}
            {...register('code')}
          />
          <FieldError errors={[formState.errors.code]} />
        </Field>
        {canRemember && days > 0 ? (
          <Field orientation="horizontal">
            <Checkbox
              id="mfa-remember"
              checked={remember}
              onCheckedChange={(checked) => {
                setRemember(checked === true)
              }}
            />
            <FieldLabel htmlFor="mfa-remember" className="font-normal">
              {t('twoFactor.remember', { count: days })}
            </FieldLabel>
          </Field>
        ) : null}
      </FieldGroup>

      {isRateLimited ? (
        <Alert variant="destructive">
          <ClockGlassIcon size="1.4em" />
          <AlertDescription>
            <span aria-hidden="true">
              {t('twoFactor.rateLimited', {
                wait: formatWait(secondsRemaining),
              })}
            </span>
            <span className="sr-only">
              {t('twoFactor.rateLimited', { wait: formatWait(lockSeconds) })}
            </span>
            <span className="mt-1 block">{t('twoFactor.lockedHelp')}</span>
            <LockedOutDialog />
          </AlertDescription>
        </Alert>
      ) : verify.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{verify.error.message}</AlertDescription>
        </Alert>
      ) : null}

      <Button
        type="submit"
        className="w-full"
        disabled={verify.isPending || isRateLimited}
      >
        {verify.isPending ? t('twoFactor.verifying') : t('twoFactor.verify')}
      </Button>

      <div className="flex items-center justify-between text-xs">
        <button
          type="button"
          onClick={onBack}
          className="flex items-center gap-1 rounded py-2 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
        >
          <ArrowLeftGlassIcon className="size-4.5" />
          {t('twoFactor.back')}
        </button>
        <button
          type="button"
          onClick={toggleMode}
          className="rounded py-2 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
        >
          {useRecoveryCode
            ? t('twoFactor.useAuthenticator')
            : t('twoFactor.useRecovery')}
        </button>
      </div>

      <details className="text-xs text-muted-foreground">
        <summary className="cursor-pointer rounded py-1 outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50">
          {t('twoFactor.cannot')}
        </summary>
        <ul className="mt-2 list-disc space-y-1 ps-4">
          <li>{t('twoFactor.helpRecovery')}</li>
          <li>{t('twoFactor.helpAdmin')}</li>
          <li>{t('twoFactor.helpServer')}</li>
        </ul>
        <LockedOutDialog username={username} />
      </details>
    </form>
  )
}
