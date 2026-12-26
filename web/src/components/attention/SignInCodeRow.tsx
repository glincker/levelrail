import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import {
  revealLoginCode,
  useDenyLoginCode,
  type SignInCodeRequest,
} from '../../queries/signIn'
import { deviceTitle } from '../signin/signInRequestHooks'

function RequestContext({ request }: { request: SignInCodeRequest }) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  return (
    <>
      <p className="text-xs text-muted-foreground">
        {t('requests.context', {
          ip: request.requester_ip,
          agent: deviceTitle(request, t),
          time: formatDateTime(new Date(request.created_at)),
        })}
      </p>
      <p className="text-xs text-muted-foreground">
        {t('request.clientReported')}
      </p>
      <p className="text-xs text-muted-foreground">{t('requests.warning')}</p>
      <p className="text-xs font-medium">{t('requests.neverShare')}</p>
    </>
  )
}

function NotMeButton({ id }: { id: string }) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  const deny = useDenyLoginCode()
  return (
    <Button
      type="button"
      size="sm"
      variant="destructive"
      className="shrink-0"
      disabled={deny.isPending}
      onClick={() => {
        deny.mutate(id)
      }}
    >
      {t('requests.notMe')}
    </Button>
  )
}

// The code is only fetched when asked for, never while rendering.
function useCode(request: SignInCodeRequest) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  const [code, setCode] = useState<string | null>(null)
  const toggle = () => {
    if (code) {
      setCode(null)
      return
    }
    revealLoginCode(request.id)
      .then((res) => setCode(res.code))
      .catch((err: unknown) => {
        toast.add({
          title:
            err instanceof Error ? err.message : t('requests.actionFailed'),
          type: 'error',
        })
      })
  }
  return {
    value: code ? (
      <span
        className="font-mono text-xl font-semibold tracking-widest max-sm:text-sm max-sm:tracking-wide"
        data-testid="sign-in-code"
      >
        {code}
      </span>
    ) : null,
    button: request.revealable ? (
      <Button
        type="button"
        size="sm"
        variant="outline"
        className="shrink-0"
        onClick={toggle}
      >
        {code ? t('requests.hide') : t('requests.show')}
      </Button>
    ) : null,
    note: request.revealable ? null : (
      <p className="text-xs text-muted-foreground">
        {t('requests.notRevealable')}
      </p>
    ),
  }
}

export function SignInCodeRow({ request }: { request: SignInCodeRequest }) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  const { value, button, note } = useCode(request)
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2">
      <KeyGlassIcon aria-hidden="true" className="size-6 shrink-0" />
      <div className="min-w-0 flex-1">
        <p className="font-medium">{t('requests.codeTitle')}</p>
        <RequestContext request={request} />
      </div>
      {value}
      {button}
      <NotMeButton id={request.id} />
      {note}
    </li>
  )
}

export function SignInCodeNotice({ request }: { request: SignInCodeRequest }) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  const { value, button, note } = useCode(request)
  return (
    <ShellNotice
      kind="signInCode"
      instance={request.id}
      tone="info"
      icon={<KeyGlassIcon />}
      text={t('requests.codeTitle')}
      extra={value}
      action={
        <>
          {button}
          <NotMeButton id={request.id} />
        </>
      }
      note={
        <>
          <RequestContext request={request} />
          {note}
        </>
      }
    />
  )
}

// ref: 47f3e962fd4e
