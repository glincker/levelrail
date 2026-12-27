import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { CircleCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useForgotPassword } from '../queries/passwordReset'
import { brandQueryOptions } from '../queries/brand'
import { loginOptionsQueryOptions } from '../queries/signIn'
import { ServerCommandDetails } from './ServerCommandDetails'
import {
  isContainerInstall,
  recoveryCommand,
  usernameArg,
} from '../lib/cliCommand'
import { ContainerNameHint } from './ContainerNameHint'
import { getLastUsername } from '../lib/authStore'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { Field, FieldLabel } from './ui/field'
import { Alert, AlertDescription, AlertTitle } from './ui/alert'

// Static for everyone, so it can say nothing about whether an account exists.
function OtherWaysIn({ username }: { username: string }) {
  const { t } = useTranslation('signIn')
  const brand = useQuery(brandQueryOptions())
  const options = useQuery(loginOptionsQueryOptions()).data
  const localVM = options?.local_vm === true
  const installKind = options?.install_kind
  return (
    <div className="space-y-5 text-sm leading-relaxed text-muted-foreground">
      <p>{t('forgot.otherWaysAdmin')}</p>
      <ServerCommandDetails
        hint={t('forgot.otherWaysHost')}
        command={recoveryCommand(
          brand.data ?? {},
          `recover-admin ${usernameArg(username)}`,
          localVM,
          installKind,
        )}
      >
        {isContainerInstall(installKind) ? (
          <ContainerNameHint kind={installKind} />
        ) : null}
        <p className="text-xs leading-relaxed">{t('forgot.resetTwoFactor')}</p>
      </ServerCommandDetails>
    </div>
  )
}

// The server answers the same way whether or not an account matched, so this form never guesses.
export function ForgotPasswordForm() {
  const { t } = useTranslation('signIn')
  const [identifier, setIdentifier] = useState('')
  const options = useQuery(loginOptionsQueryOptions())
  const forgotPassword = useForgotPassword()

  if (options.isPending) {
    return (
      <p className="text-sm text-muted-foreground">{t('forgot.checking')}</p>
    )
  }

  // Unknown counts as unavailable: never promise a message this server may not send.
  if (options.data?.email_configured !== true) {
    return (
      <div className="space-y-3">
        <p className="text-base leading-relaxed text-foreground">
          {t('forgot.unavailable')}
        </p>
        <OtherWaysIn username={getLastUsername()} />
      </div>
    )
  }

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        forgotPassword.mutate(identifier.trim())
      }}
    >
      <p className="text-sm text-muted-foreground">{t('forgot.hint')}</p>

      <Field>
        <FieldLabel htmlFor="forgot-password-identifier">
          {t('forgot.identifier')}
        </FieldLabel>
        <Input
          id="forgot-password-identifier"
          name="username"
          type="text"
          required
          autoComplete="username"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          value={identifier}
          onChange={(e) => {
            setIdentifier(e.target.value)
          }}
          disabled={forgotPassword.isPending || forgotPassword.isSuccess}
        />
      </Field>

      {forgotPassword.isSuccess ? (
        <>
          <Alert>
            <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
            <AlertTitle>{t('forgot.received')}</AlertTitle>
            <AlertDescription>{t('forgot.receivedBody')}</AlertDescription>
          </Alert>
          <OtherWaysIn username={identifier || getLastUsername()} />
        </>
      ) : forgotPassword.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{forgotPassword.error.message}</AlertDescription>
        </Alert>
      ) : null}

      <Button
        type="submit"
        className="w-full"
        disabled={forgotPassword.isPending || forgotPassword.isSuccess}
      >
        {forgotPassword.isPending ? t('forgot.sending') : t('forgot.send')}
      </Button>
    </form>
  )
}
