import { useEffect, useRef } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { previewSessionLink, useConsumeSessionLink } from '../queries/auth'
import { Alert, AlertDescription } from './ui/alert'
import { Button } from './ui/button'

const quietLink =
  'block text-center text-sm text-muted-foreground hover:text-foreground'

/** SessionLinkPanel redeems a one-time link, asking first whenever someone else could have sent it or it would replace a session. */
export function SessionLinkPanel({
  token,
  onDismiss,
}: {
  token: string
  onDismiss?: () => void
}) {
  const { t } = useTranslation('common')
  const { t: ts } = useTranslation('signIn')
  const preview = useQuery({
    queryKey: ['auth', 'session-link-preview', token],
    queryFn: ({ signal }) => previewSessionLink(token, signal),
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const consume = useConsumeSessionLink()
  const link = preview.data
  const needsChoice =
    link !== undefined && (link.confirm_required || link.different_account)
  const started = useRef(false)
  const { mutate } = consume
  useEffect(() => {
    if (!link || needsChoice || started.current) {
      return
    }
    started.current = true
    mutate({ token })
  }, [link, needsChoice, token, mutate])

  if (consume.isError || (preview.isError && consume.isIdle)) {
    return (
      <>
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{t('sessionLink.invalid')}</AlertDescription>
        </Alert>
        <Link to="/login" onClick={onDismiss} className={quietLink}>
          {t('sessionLink.backToSignIn')}
        </Link>
      </>
    )
  }

  if (!link || !needsChoice || !consume.isIdle) {
    return (
      <p className="text-center text-sm text-muted-foreground">
        {t('sessionLink.signingIn')}
      </p>
    )
  }

  const other = link.different_account
  const values = { email: link.email, current: link.current_email ?? '' }
  return (
    <>
      <div className="space-y-2 text-center">
        <h1 className="text-base font-medium break-words text-foreground">
          {ts(other ? 'link.switchTitle' : 'link.confirmTitle', values)}
        </h1>
        <p className="text-sm break-words text-muted-foreground">
          {ts(other ? 'link.switchBody' : 'link.confirmBody', values)}
        </p>
      </div>
      <Button
        type="button"
        className="w-full"
        onClick={() => {
          mutate({ token, confirm: true, switchAccount: other })
        }}
      >
        {ts(other ? 'link.switch' : 'link.confirm')}
      </Button>
      <Link
        to={link.current_email ? '/' : '/login'}
        onClick={onDismiss}
        className={quietLink}
      >
        {ts(link.current_email ? 'link.stay' : 'link.cancel')}
      </Link>
    </>
  )
}

// ref: eed0b8f7d08f
