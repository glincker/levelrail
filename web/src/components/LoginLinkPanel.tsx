import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useFinishSignIn } from '../queries/auth'
import { previewLoginLink, useRedeemLoginLink } from '../queries/loginLinks'
import { clearSessionCache } from '../queries/shell'
import { ApiError } from '../lib/apiError'
import { TwoFactorVerifyForm } from './TwoFactorVerifyForm'
import { Alert, AlertDescription } from './ui/alert'
import { Button } from './ui/button'

const quietLink =
  'block text-center text-sm text-muted-foreground hover:text-foreground'

/** LoginLinkPanel redeems a one-time link only after a click, so link previewers cannot use it up. */
export function LoginLinkPanel({
  token,
  onDismiss,
}: {
  token: string
  onDismiss?: () => void
}) {
  const { t } = useTranslation('loginLinks')
  const queryClient = useQueryClient()
  const finish = useFinishSignIn()
  const redeem = useRedeemLoginLink()
  const [mfaToken, setMfaToken] = useState<string | null>(null)
  const preview = useQuery({
    queryKey: ['auth', 'login-link-preview', token],
    queryFn: () => previewLoginLink(token),
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })

  if (mfaToken) {
    return (
      <TwoFactorVerifyForm mfaToken={mfaToken} onBack={() => onDismiss?.()} />
    )
  }

  const error = redeem.error ?? preview.error
  if (error) {
    const invalid = error instanceof ApiError && error.status === 401
    return (
      <>
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {invalid ? t('redeem.invalid') : error.message}
          </AlertDescription>
        </Alert>
        <Link to="/login" onClick={onDismiss} className={quietLink}>
          {t('redeem.back')}
        </Link>
      </>
    )
  }

  const link = preview.data
  if (!link) {
    return (
      <p className="text-center text-sm text-muted-foreground">
        {t('redeem.checking')}
      </p>
    )
  }

  const other = link.different_account
  const values = { email: link.email, current: link.current_email ?? '' }
  return (
    <>
      <div className="space-y-2 text-center">
        <h1 className="text-base font-medium break-words text-foreground">
          {t('redeem.title', values)}
        </h1>
        <p className="text-sm break-words text-muted-foreground">
          {t(other ? 'redeem.switchBody' : 'redeem.body', values)}
        </p>
      </div>
      <Button
        type="button"
        className="w-full"
        disabled={redeem.isPending}
        onClick={() => {
          redeem.mutate(
            { token, switchAccount: other },
            {
              onSuccess: (result) => {
                if ('mfa_required' in result) {
                  setMfaToken(result.mfa_token)
                  return
                }
                if (other) {
                  clearSessionCache(queryClient)
                }
                finish(result.username)
              },
            },
          )
        }}
      >
        {t(other ? 'redeem.switch' : 'redeem.signIn')}
      </Button>
      <Link
        to={link.current_email ? '/' : '/login'}
        onClick={onDismiss}
        className={quietLink}
      >
        {t('redeem.cancel')}
      </Link>
    </>
  )
}

// ref: e74a8424a8cb
