import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ExternalLinkGlassIcon,
  KeyGlassIcon,
  LockGlassIcon,
  MailGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import { directUrl } from '../../lib/firstApp'
import { useAppEmail } from '../../queries/appEmail'
import {
  useAppLoginGate,
  useReleaseSetupHold,
} from '../../queries/appLoginGate'
import { useAppUrls } from '../../queries/appUrls'
import type { ServiceTemplateDetail } from '../../queries/serviceTemplates'
import type { AppDetail } from '../../types/appDetail'
import type { TemplateAccess } from '../../types/compose'
import { useDomainUrl } from '../overview/useAppUrl'
import { templateUsername } from './templateAccess'

export type GuideApp = Pick<
  AppDetail,
  'name' | 'domains' | 'env' | 'secret_env'
>

const ROW = 'flex min-w-0 items-start gap-2'

function LoginLine({
  app,
  access,
}: Readonly<{ app: GuideApp; access: TemplateAccess }>) {
  const { t } = useTranslation('templates')
  const user = templateUsername(app, access)
  const passwordKey = access.password_env ?? ''
  const text = () => {
    switch (access.kind) {
      case 'first_visitor':
        return t('login.firstVisitor')
      case 'signup':
        return t('login.signup')
      case 'none':
        return t('login.none')
      case 'default':
        return t('login.default', {
          user: access.username ?? '',
          password: access.password ?? '',
        })
      case 'logs':
        return access.file
          ? t('login.file', { user, file: access.file })
          : t('login.logs', { user })
      default:
        return user
          ? t('login.generated', { user, key: passwordKey })
          : t('login.generatedNoUser', { key: passwordKey })
    }
  }
  return (
    <p className={ROW}>
      <KeyGlassIcon className="size-5 shrink-0" aria-hidden="true" />
      <span>
        {text()}{' '}
        {access.kind === 'generated' ? (
          <Link
            to="/apps/$name/environment"
            params={{ name: app.name }}
            className="text-primary underline underline-offset-4"
          >
            {t('login.openEnvironment')}
          </Link>
        ) : null}
      </span>
    </p>
  )
}

/** Says whether the app is closed until its first account exists, and opens it on request. */
function HoldState({
  app,
  firstVisitor,
}: Readonly<{ app: GuideApp; firstVisitor: boolean }>) {
  const { t } = useTranslation('templates')
  const [confirmOpen, setConfirmOpen] = useState(false)
  const gate = useAppLoginGate(app.name)
  const release = useReleaseSetupHold(app.name)

  if (gate.isPending) {
    return (
      <p className="text-muted-foreground" role="status">
        {t('login.checking')}
      </p>
    )
  }
  if (gate.isError) {
    return firstVisitor ? (
      <div className="flex flex-wrap items-center gap-2">
        <p className="text-muted-foreground">{t('login.stateUnknown')}</p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void gate.refetch()}
        >
          {t('login.retry')}
        </Button>
      </div>
    ) : null
  }
  if (!gate.data.enabled) {
    return firstVisitor ? (
      <p className={ROW}>
        <TriangleAlertGlassIcon
          className="size-5 shrink-0 text-tone-warning"
          aria-hidden="true"
        />
        <span>{t('login.open')}</span>
      </p>
    ) : null
  }
  if (!gate.data.setup_hold) {
    return (
      <p className={ROW}>
        <LockGlassIcon className="size-5 shrink-0" aria-hidden="true" />
        <span>{t('login.gated')}</span>
      </p>
    )
  }

  const open = () => {
    release.mutate(undefined, {
      onSuccess: () => {
        setConfirmOpen(false)
        toast.add({ title: t('login.released'), type: 'success' })
      },
    })
  }
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <p className={ROW}>
        <LockGlassIcon className="size-5 shrink-0" aria-hidden="true" />
        <span>{t('login.held')}</span>
      </p>
      {(gate.data.warnings ?? []).length > 0 ? (
        <p className={ROW}>
          <TriangleAlertGlassIcon
            className="size-5 shrink-0 text-tone-warning"
            aria-hidden="true"
          />
          <span>{t('login.bypass')}</span>
        </p>
      ) : null}
      <div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            release.reset()
            setConfirmOpen(true)
          }}
        >
          {t('login.release')}
        </Button>
      </div>
      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={t('login.releaseTitle')}
        description={t('login.releaseDescription')}
        confirmLabel={t('login.release')}
        pendingLabel={t('login.releasing')}
        pending={release.isPending}
        error={release.isError ? release.error.message : undefined}
        focusCancel
        onConfirm={open}
      />
    </div>
  )
}

function MailState({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('templates')
  const email = useAppEmail(appName)
  const isRoot = useIsRoot()
  if (email.isPending) return null
  const data = email.data
  const attached = data?.attached === true
  const text = () => {
    if (email.isError) return t('login.mailUnknown')
    if (attached) {
      return t('login.mailConnected', {
        provider: data?.provider_name || data?.provider_id || '',
      })
    }
    return isRoot ? t('login.mailMissing') : t('login.mailAskRoot')
  }
  return (
    <div className={ROW}>
      <MailGlassIcon className="size-5 shrink-0" aria-hidden="true" />
      <p>
        {text()}{' '}
        {!attached && !email.isError && isRoot ? (
          <Link
            to="/apps/$name/integrations"
            params={{ name: appName }}
            className="text-primary underline underline-offset-4"
          >
            {t('login.mailConnect')}
          </Link>
        ) : null}
      </p>
    </div>
  )
}

/** How to get into a freshly installed template: page, login, sign-in hold and mail. */
export function TemplateLoginGuide({
  app,
  template,
}: Readonly<{ app: GuideApp; template: ServiceTemplateDetail }>) {
  const { t } = useTranslation('templates')
  const urls = useAppUrls(app.name)
  const toUrl = useDomainUrl()
  const access = template.access
  if (!access) return null
  const host = app.domains?.[0]
  const base = host ? toUrl(host) : directUrl(urls.data)
  const firstVisitor = access.kind === 'first_visitor'

  return (
    <div className="flex min-w-0 flex-col gap-3 text-sm [overflow-wrap:anywhere]">
      <LoginLine app={app} access={access} />
      <HoldState app={app} firstVisitor={firstVisitor} />
      {template.mail ? <MailState appName={app.name} /> : null}
      {base ? (
        <div>
          <a
            href={`${base.replace(/\/$/, '')}${access.path ?? ''}`}
            target="_blank"
            rel="noreferrer noopener"
            className={buttonVariants({ size: 'sm' })}
          >
            <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
            {firstVisitor ? t('login.openSetup') : t('login.openLogin')}
          </a>
        </div>
      ) : (
        <p className="text-muted-foreground">{t('result.addressPending')}</p>
      )}
    </div>
  )
}

// ref: 17339138c4bc
