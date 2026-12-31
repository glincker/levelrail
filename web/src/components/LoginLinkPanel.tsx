import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ClockGlassIcon,
  LockOpenGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useAuthUsername } from '../hooks/useAuthUsername'
import { useNow } from '../hooks/useNow'
import { useFinishSignIn } from '../queries/auth'
import {
  previewLoginLink,
  useRedeemLoginLink,
  type LoginLinkRole,
} from '../queries/loginLinks'
import { clearSessionCache } from '../queries/shell'
import { ApiError } from '../lib/apiError'
import { activeClient } from '../lib/cliCommand'
import { isInsecureRemoteConnection } from '../lib/connection'
import { ServerAddressNote } from './ServerAddressNote'
import { TwoFactorVerifyForm } from './TwoFactorVerifyForm'
import { UserAvatar } from './UserAvatar'
import { Alert, AlertDescription } from './ui/alert'
import { Badge } from './ui/badge'
import { Button, buttonVariants } from './ui/button'
import { CommandBlock } from './ui/code-block'
import { Display, Lede } from './ui/typography'
import { cn } from '@/lib/utils'
import { useServerBase } from '../lib/serverAddress'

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
    queryFn: ({ signal }) => previewLoginLink(token, signal),
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const now = useNow()
  const link = preview.data
  const secondsLeft = link
    ? Math.max(0, Math.ceil((Date.parse(link.expires_at) - now) / 1000))
    : null

  // The server decides expiry (the browser clock may be off), so ask once at zero.
  const rechecked = useRef(false)
  const lapsed = secondsLeft === 0 && redeem.isIdle && !mfaToken
  const { refetch } = preview
  useEffect(() => {
    if (!lapsed || rechecked.current) return
    rechecked.current = true
    void refetch()
  }, [lapsed, refetch])

  if (mfaToken) {
    return (
      <TwoFactorVerifyForm mfaToken={mfaToken} onBack={() => onDismiss?.()} />
    )
  }

  const back = (
    <Link
      to="/login"
      onClick={onDismiss}
      className={cn(buttonVariants({ variant: 'outline' }), 'w-full')}
    >
      {t('redeem.back')}
    </Link>
  )

  const error = redeem.error ?? preview.error
  if (error) {
    if (error instanceof ApiError && error.status === 401) {
      return <UnusableLink back={back} />
    }
    return (
      <div className="space-y-4">
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
        {back}
      </div>
    )
  }

  if (!link || secondsLeft === null) {
    return (
      <p role="status" className="text-center text-sm text-muted-foreground">
        {t('redeem.checking')}
      </p>
    )
  }

  const other = link.different_account
  const current = link.current_email ?? ''
  const values = { email: link.email, current }
  const minutes = Math.floor(secondsLeft / 60)
  const seconds = String(secondsLeft % 60).padStart(2, '0')

  return (
    <div className="space-y-4">
      <div className="space-y-1.5">
        <Display as="h1" size="greeting">
          {t(other ? 'redeem.switchTitle' : 'redeem.confirmTitle')}
        </Display>
        <Lede>{t(other ? 'redeem.switchBody' : 'redeem.body', values)}</Lede>
      </div>

      <ul className="divide-y divide-border rounded-lg border border-border">
        {other ? (
          <AccountRow email={current} label={t('redeem.signedInNow')} />
        ) : null}
        <AccountRow
          email={link.email}
          role={link.role}
          label={other ? t('redeem.switchingTo') : undefined}
        />
      </ul>

      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
        <dt className="text-muted-foreground">{t('redeem.server')}</dt>
        <dd className="text-right font-mono break-all text-foreground">
          {window.location.host}
        </dd>
        <dt className="text-muted-foreground">{t('redeem.expiresIn')}</dt>
        <dd className="text-right text-foreground tabular-nums">
          {`${String(minutes)}:${seconds}`}
        </dd>
        <dt className="text-muted-foreground">{t('redeem.uses')}</dt>
        <dd className="text-right text-foreground">{t('redeem.once')}</dd>
      </dl>

      {isInsecureRemoteConnection(window.location) ? (
        <Alert className="border-tone-warning-border bg-tone-warning-soft text-tone-warning">
          <LockOpenGlassIcon size="1.4em" />
          <AlertDescription>{t('redeem.insecure')}</AlertDescription>
        </Alert>
      ) : null}

      <div className="flex gap-2">
        <Link
          to={current ? '/' : '/login'}
          onClick={onDismiss}
          className={cn(buttonVariants({ variant: 'outline' }), 'flex-1')}
        >
          {t('redeem.cancel')}
        </Link>
        <Button
          type="button"
          className="flex-1"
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
                  finish(result)
                },
              },
            )
          }}
        >
          {t(other ? 'redeem.switch' : 'redeem.signIn')}
        </Button>
      </div>
    </div>
  )
}

function AccountRow({
  email,
  role,
  label,
}: {
  email: string
  role?: LoginLinkRole
  label?: string
}) {
  const { t } = useTranslation('loginLinks')
  return (
    <li className="flex items-center gap-3 px-3 py-2.5">
      <UserAvatar name={email} />
      <div className="min-w-0 flex-1">
        {label ? (
          <p className="text-xs text-muted-foreground">{label}</p>
        ) : null}
        <p className="text-sm font-medium break-all text-foreground">{email}</p>
      </div>
      {role ? (
        <Badge variant="outline">{t(`redeem.role.${role}`)}</Badge>
      ) : null}
    </li>
  )
}

/** UnusableLink explains a refused link and how to get a new one. */
function UnusableLink({ back }: { back: ReactNode }) {
  const { t } = useTranslation('loginLinks')
  const signedIn = useAuthUsername() !== null
  const { base } = useServerBase()
  const command = `${activeClient()} auth login-link --api-url ${base}`
  return (
    <div className="space-y-4">
      <div role="alert" className="space-y-1.5">
        <ClockGlassIcon className="text-tone-warning" size="2em" />
        <Display as="h1" size="greeting">
          {t('redeem.invalidTitle')}
        </Display>
        <Lede>{t('redeem.invalid')}</Lede>
      </div>
      <div className="space-y-1.5">
        <p className="text-sm text-muted-foreground">{t('redeem.newLink')}</p>
        <CommandBlock code={command} wrap />
        <p className="text-xs text-muted-foreground">
          {t('redeem.whereToRun')}
        </p>
        {signedIn ? <ServerAddressNote /> : null}
      </div>
      {back}
    </div>
  )
}

// ref: e74a8424a8cb
