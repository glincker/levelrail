import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { PasswordStrengthMeter } from '@/components/account/PasswordStrengthMeter'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { clearStoredUsername, setStoredUsername } from '../lib/authStore'
import { logout } from '../queries/auth'
import { sessionQueryOptions } from '../queries/security'
import { useAcceptTeamInvite } from '../queries/teams'

interface AcceptTeamInviteSearch {
  token: string
}

function validateSearch(
  search: Record<string, unknown>,
): AcceptTeamInviteSearch {
  return { token: typeof search.token === 'string' ? search.token : '' }
}

// The fragment form never reaches a server or access log.
function tokenFromHash(hash: string): string {
  return new URLSearchParams(hash.replace(/^#/, '')).get('token') ?? ''
}

// The token rides in the fragment, which login keeps and never sends or stores.
function SignInLink({ token }: { token: string }) {
  const { t } = useTranslation('teams')
  return (
    <Link
      to="/login"
      search={{ redirect: '/accept-team-invite' }}
      hash={new URLSearchParams({ token }).toString()}
      // A stale remembered name would make login skip its form.
      onClick={clearStoredUsername}
      className="text-sm font-medium underline"
    >
      {t('accept.haveAccount')}
    </Link>
  )
}

interface InvitePreview {
  team_name: string
  role: string
  email: string
}

// A 401 resolves to null instead of throwing, so the shell's global 401
// handler does not bounce a signed out invitee to the login page.
async function fetchPreview(token: string): Promise<InvitePreview | null> {
  const res = await fetch(`/api/v1/team-invites/${encodeURIComponent(token)}`)
  if (res.status === 401) {
    return null
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, 'invite lookup failed'),
    )
  }
  return (await res.json()) as InvitePreview
}

// Public: a signed in visitor joins with their account; anyone else creates
// an account that belongs to the invite's team only.
export const Route = createFileRoute('/accept-team-invite')({
  validateSearch,
  component: AcceptTeamInvitePage,
})

function AcceptTeamInvitePage() {
  const { t } = useTranslation('teams')
  const { token: queryToken } = Route.useSearch()
  const token = tokenFromHash(window.location.hash) || queryToken
  const navigate = useNavigate()
  const accept = useAcceptTeamInvite()
  const preview = useQuery({
    queryKey: ['team-invite-preview', token],
    queryFn: () => fetchPreview(token),
    enabled: token !== '',
    retry: false,
  })
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [name, setName] = useState('')
  const invite = preview.data ?? null
  const signedIn = invite !== null
  // Only once signed in: a signed out session lookup would bounce to login.
  const session = useQuery({ ...sessionQueryOptions(), enabled: signedIn })
  const account = session.data?.username ?? ''
  // The server refuses an email bound invite from any other account.
  const wrongAccount =
    account !== '' &&
    !!invite?.email &&
    invite.email.toLowerCase() !== account.toLowerCase()
  const notSignedIn = preview.isSuccess && invite === null
  const invalid = token === '' || preview.isError
  // A refused token is an invalid invite; anything else is a failed load.
  const loadFailed =
    preview.isError &&
    !(preview.error instanceof ApiError && preview.error.status < 500)

  return (
    <div className="flex min-h-screen items-center justify-center p-4">
      <Card className="w-full max-w-md">
        <CardHeader>
          <CardTitle>{t('accept.title')}</CardTitle>
          <CardDescription>
            {invite
              ? t('accept.summary', {
                  team: invite.team_name,
                  role: t(`roles.${invite.role as 'viewer'}`),
                })
              : t('accept.description')}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {loadFailed ? (
            <LoadError
              error={preview.error}
              onRetry={() => void preview.refetch()}
            />
          ) : invalid ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>
                {token === '' ? t('accept.missing') : t('accept.invalid')}
              </AlertDescription>
            </Alert>
          ) : (
            <form
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault()
                accept.mutate(
                  signedIn
                    ? { token }
                    : { token, email, password, display_name: name },
                  {
                    onSuccess: (accepted) => {
                      // Without this the route guard sends the new session to /login.
                      if (!signedIn) setStoredUsername(accepted.email)
                      toast.add({ title: t('accept.joined'), type: 'success' })
                      void navigate({
                        to:
                          accepted.role === 'developer'
                            ? '/start-developer'
                            : '/',
                      })
                    },
                  },
                )
              }}
            >
              {wrongAccount ? (
                <Alert>
                  <TriangleAlertGlassIcon
                    className="text-tone-warning"
                    size="1.7em"
                  />
                  <AlertDescription className="break-all">
                    {t('accept.wrongAccount', {
                      email: invite.email,
                      account,
                    })}
                  </AlertDescription>
                </Alert>
              ) : (
                <p className="text-sm text-muted-foreground">
                  {!signedIn
                    ? t('accept.newAccountHint')
                    : account
                      ? t('accept.joiningAs', { account })
                      : t('accept.signedInHint')}
                </p>
              )}
              {notSignedIn && (
                <>
                  <Field>
                    <FieldLabel htmlFor="tinv-email">
                      {t('accept.email')}
                    </FieldLabel>
                    <Input
                      id="tinv-email"
                      type="email"
                      autoComplete="email"
                      value={email}
                      onChange={(e) => {
                        setEmail(e.target.value)
                      }}
                      aria-describedby="tinv-email-hint"
                    />
                    <p
                      id="tinv-email-hint"
                      className="text-xs text-muted-foreground"
                    >
                      {t('accept.emailHint')}
                    </p>
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="tinv-name">
                      {t('accept.name')}
                    </FieldLabel>
                    <Input
                      id="tinv-name"
                      value={name}
                      onChange={(e) => {
                        setName(e.target.value)
                      }}
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="tinv-password">
                      {t('accept.password')}
                    </FieldLabel>
                    <Input
                      id="tinv-password"
                      type="password"
                      autoComplete="new-password"
                      value={password}
                      onChange={(e) => {
                        setPassword(e.target.value)
                      }}
                    />
                    {password ? (
                      <PasswordStrengthMeter password={password} />
                    ) : null}
                  </Field>
                </>
              )}
              {accept.isError && (
                <Alert variant="destructive">
                  <TriangleAlertGlassIcon
                    className="text-tone-warning"
                    size="1.7em"
                  />
                  <AlertDescription>
                    {accept.error.message}
                    {notSignedIn &&
                    accept.error instanceof ApiError &&
                    accept.error.status === 409 ? (
                      <>
                        {' '}
                        <SignInLink token={token} />
                      </>
                    ) : null}
                  </AlertDescription>
                </Alert>
              )}
              {wrongAccount ? (
                <Button
                  type="button"
                  className="w-full"
                  onClick={() => {
                    // Reloading keeps the token and shows the signed out form.
                    void logout().finally(() => {
                      clearStoredUsername()
                      window.location.reload()
                    })
                  }}
                >
                  {t('accept.switchAccount')}
                </Button>
              ) : (
                <Button
                  type="submit"
                  className="w-full"
                  disabled={accept.isPending || preview.isPending}
                >
                  {t('accept.submit')}
                </Button>
              )}
              {notSignedIn ? (
                <p className="text-center">
                  <SignInLink token={token} />
                </p>
              ) : null}
            </form>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
