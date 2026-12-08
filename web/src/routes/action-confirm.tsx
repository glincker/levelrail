import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PageTemplate } from '../components/shell/PageTemplate'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../lib/apiError'
import {
  peekActionLink,
  useActionLink,
  useConfirmActionLink,
  type ActionLink,
} from '../queries/actionLinks'

export const Route = createFileRoute('/action-confirm')({
  validateSearch: (search: Record<string, unknown>) => ({
    t: typeof search.t === 'string' ? search.t : '',
  }),
  component: ActionConfirmPage,
})

function ActionConfirmPage() {
  const { t } = useTranslation('actionConfirm')
  const { t: token } = Route.useSearch()
  const peek = peekActionLink(token)
  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      width="narrow"
    >
      {peek ? (
        <ConfirmCard app={peek.app} token={token} />
      ) : (
        <Alert variant="danger">
          <AlertDescription>{t('invalid')}</AlertDescription>
        </Alert>
      )}
    </PageTemplate>
  )
}

function ConfirmCard({ app, token }: { app: string; token: string }) {
  const { t } = useTranslation('actionConfirm')
  const link = useActionLink(app, token)
  if (link.isPending) {
    return <p className="text-muted-foreground text-sm">{t('loading')}</p>
  }
  if (link.isError) {
    const err = link.error
    const status = err instanceof ApiError ? err.status : 0
    const key = status === 404 ? 'off' : 'invalid'
    const known = err.message
    const msg = known.includes('expired')
      ? t('expired')
      : known.includes('already used')
        ? t('used')
        : t(key)
    return (
      <Alert variant="danger">
        <AlertDescription>{msg}</AlertDescription>
      </Alert>
    )
  }
  return <ConfirmBody link={link.data} token={token} />
}

function ConfirmBody({ link, token }: { link: ActionLink; token: string }) {
  const { t } = useTranslation('actionConfirm')
  const confirm = useConfirmActionLink(link.app)
  const isRollback = link.action === 'rollback'
  const blocked = isRollback && !link.target_deploy_id

  const run = () =>
    confirm.mutate(
      {
        action: link.action,
        token,
        reason: t('mute.reason'),
      },
      {
        onSuccess: () =>
          toast.add({ title: t(`${link.action}.done`), type: 'success' }),
        onError: (e) =>
          toast.add({
            title: t('failed', { message: e.message }),
            type: 'error',
          }),
      },
    )

  return (
    <div className="flex flex-col gap-3">
      <h2 className="text-base font-medium">
        {t(`${link.action}.heading`, { app: link.app })}
      </h2>
      <p className="text-muted-foreground text-sm">
        {isRollback
          ? t('rollback.summary', {
              app: link.app,
              image: link.target_image ?? '',
              deploy: link.ref,
            })
          : t('mute.summary', { app: link.app, rule: link.ref })}
      </p>
      {blocked ? (
        <Alert variant="warning">
          <AlertDescription>{t('rollback.noTarget')}</AlertDescription>
        </Alert>
      ) : null}
      <div className="flex items-center gap-2">
        <Button
          onClick={run}
          disabled={blocked || confirm.isPending || confirm.isSuccess}
        >
          {t(`${link.action}.confirm`)}
        </Button>
        <Link
          to="/apps/$name/overview"
          params={{ name: link.app }}
          className={buttonVariants({ variant: 'ghost' })}
        >
          {t('cancel')}
        </Link>
      </div>
    </div>
  )
}

// ref: 6e27079673ef
