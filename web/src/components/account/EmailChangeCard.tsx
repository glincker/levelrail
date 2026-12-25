import { useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  MailGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { CardError, SecurityRow } from './AccountCardStates'
import {
  emailChangeStatusQueryOptions,
  useConfirmEmailChange,
  useRequestEmailChange,
  type AccountApiError,
} from '../../queries/accountSelf'
import { useSession } from '../../queries/security'

const CONFIRM_PARAM = 'confirm_email'

function readConfirmToken(): string {
  return (
    new URLSearchParams(window.location.hash.replace(/^#/, '')).get(
      CONFIRM_PARAM,
    ) ?? ''
  )
}

function clearConfirmParam(): void {
  const url = new URL(window.location.href)
  url.hash = ''
  window.history.replaceState(window.history.state, '', url)
}

type TFn = ReturnType<
  typeof import('react-i18next').useTranslation<'account'>
>['t']

function requestErrorText(error: AccountApiError, t: TFn): string {
  switch (error.code) {
    case 'step_up_locked':
      return t('email.locked')
    case 'step_up_invalid':
      return t('email.invalid')
    case 'email_not_configured':
      return t('email.notConfigured')
    case 'email_change_limited':
      return t('email.rateLimited')
    default:
      return error.status === 400 ? t('email.badAddress') : error.message
  }
}

function ConfirmBanner({ token }: { token: string }) {
  const { t } = useTranslation('account')
  const confirm = useConfirmEmailChange()
  const started = useRef(false)

  useEffect(() => {
    if (started.current) return
    started.current = true
    confirm.mutate(token, { onSettled: clearConfirmParam })
  }, [confirm, token])

  if (confirm.isPending || confirm.isIdle) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        {t('email.confirming')}
      </p>
    )
  }
  if (confirm.isError) {
    return (
      <Alert variant="destructive">
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
        <AlertDescription>
          {confirm.error.code === 'email_taken'
            ? t('email.emailTaken')
            : t('email.confirmFailed')}
        </AlertDescription>
      </Alert>
    )
  }
  return (
    <Alert>
      <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
      <AlertDescription>
        {t('email.confirmed', { email: confirm.data.email })}
      </AlertDescription>
    </Alert>
  )
}

export function EmailRow() {
  const { t } = useTranslation('account')
  const { t: ts } = useTranslation('settings')
  const { data: session } = useSession()
  const status = useQuery(emailChangeStatusQueryOptions())
  const [token] = useState(readConfirmToken)
  const [open, setOpen] = useState(false)
  const available = status.data?.available
  // The session's sign-in name can be a plain username.
  const hasAddress = session.username.includes('@')

  return (
    <SecurityRow
      icon={<MailGlassIcon />}
      title={t('email.title')}
      on={hasAddress}
      info={
        available === false ? t('email.notConfigured') : t('email.description')
      }
      hint={
        <>
          <p className="break-all">
            {hasAddress ? session.username : t('email.noAddress')}
          </p>
          {available && !session.has_password ? (
            <p>{t('email.passwordRequired')}</p>
          ) : null}
        </>
      }
      actions={
        available === false ? (
          <Link
            to="/settings/email"
            className={cn(
              buttonVariants({
                variant: hasAddress ? 'outline' : 'tinted',
                size: 'sm',
              }),
            )}
            aria-label={ts('accountPage.signIn.setUpLabel', {
              name: t('email.title'),
            })}
          >
            {ts('accountPage.signIn.setUp')}
          </Link>
        ) : available && session.has_password ? (
          <Button
            type="button"
            size="sm"
            variant={hasAddress ? 'outline' : 'tinted'}
            aria-label={ts('accountPage.signIn.changeEmail')}
            onClick={() => setOpen(true)}
          >
            {ts('accountPage.signIn.change')}
          </Button>
        ) : null
      }
    >
      {token !== '' ? <ConfirmBanner token={token} /> : null}
      {status.isError ? (
        <CardError
          retrying={status.isFetching}
          onRetry={() => void status.refetch()}
        />
      ) : null}
      {open ? <EmailModal onClose={() => setOpen(false)} /> : null}
    </SecurityRow>
  )
}

function EmailModal({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('account')
  const formId = useId()
  const request = useRequestEmailChange()
  const [newEmail, setNewEmail] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [needCode, setNeedCode] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    request.mutate(
      { new_email: newEmail.trim(), password, code: code || undefined },
      {
        onSuccess: () => {
          setPassword('')
          setCode('')
        },
        onError: (err) => {
          if (err.code === 'step_up_code_required') {
            setNeedCode(true)
            setError(t('email.codeHint'))
            return
          }
          setError(requestErrorText(err, t))
        },
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="sm"
      title={t('email.title')}
      subtitle={t('email.description')}
    >
      {request.isSuccess ? (
        <Alert>
          <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
          <AlertDescription>{t('email.sent')}</AlertDescription>
        </Alert>
      ) : (
        <form id={formId} className="space-y-3" onSubmit={submit}>
          <div className="space-y-1.5">
            <Label htmlFor="new-email">{t('email.newEmail')}</Label>
            <Input
              id="new-email"
              type="email"
              autoComplete="email"
              required
              value={newEmail}
              onChange={(e) => setNewEmail(e.target.value)}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="new-email-password">{t('email.password')}</Label>
            <Input
              id="new-email-password"
              type="password"
              autoComplete="current-password"
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </div>
          {needCode ? (
            <div className="space-y-1.5">
              <Label htmlFor="new-email-code">{t('email.code')}</Label>
              <Input
                id="new-email-code"
                inputMode="numeric"
                autoComplete="one-time-code"
                value={code}
                onChange={(e) => setCode(e.target.value)}
              />
            </div>
          ) : null}
          {error ? (
            <Alert variant="destructive" role="alert">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          ) : null}
        </form>
      )}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('common.cancel')}
        </Button>
        {request.isSuccess ? null : (
          <Button
            type="submit"
            form={formId}
            disabled={request.isPending}
            writeAction
          >
            {request.isPending ? t('email.sending') : t('email.send')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}
