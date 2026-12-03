import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { CircleCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useForgotPassword } from '../queries/passwordReset'
import { brandQueryOptions } from '../queries/brand'
import { loginOptionsQueryOptions } from '../queries/signIn'
import { CopyLine } from './LockedOutDialog'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { Field, FieldLabel } from './ui/field'
import { Alert, AlertDescription, AlertTitle } from './ui/alert'

// Static for everyone, so it can say nothing about whether an account exists.
function OtherWaysIn() {
  const brand = useQuery(brandQueryOptions())
  const bin = brand.data?.BinaryName || 'server-binary'
  return (
    <div className="space-y-2 text-sm text-muted-foreground">
      <p>Ask an administrator of this server to help you back in.</p>
      <p>If you run the server, set a new password on the host:</p>
      <CopyLine
        value={`sudo ${bin} recover-admin --username <your username>`}
      />
      <p>Add --reset-2fa if you also lost your second factor.</p>
    </div>
  )
}

// The server answers the same way whether or not an account matched, so this form never guesses.
export function ForgotPasswordForm() {
  const [identifier, setIdentifier] = useState('')
  const options = useQuery(loginOptionsQueryOptions())
  const forgotPassword = useForgotPassword()

  if (options.isPending) {
    return <p className="text-sm text-muted-foreground">Checking...</p>
  }

  // Unknown counts as unavailable: never promise a message this server may not send.
  if (options.data?.email_configured !== true) {
    return (
      <div className="space-y-3">
        <p className="text-sm text-foreground">
          Password reset by email is not available on this server.
        </p>
        <OtherWaysIn />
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
      <p className="text-sm text-muted-foreground">
        A reset link can only reach accounts that sign in with an email address.
      </p>

      <Field>
        <FieldLabel htmlFor="forgot-password-identifier">
          Email or username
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
            <AlertTitle>Request received</AlertTitle>
            <AlertDescription>
              If that matches an account with an email address, a reset link is
              on its way.
            </AlertDescription>
          </Alert>
          <OtherWaysIn />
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
        {forgotPassword.isPending ? 'Sending...' : 'Send reset link'}
      </Button>
    </form>
  )
}
