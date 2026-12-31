import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { LoadError } from '@/components/LoadError'
import { apiRequest } from '../../lib/apiRequest'
import { useApiMutation } from '../../queries/useApiMutation'
import { useDatabaseLinks } from '../../queries/databaseLinks'

type LinkLogin = {
  app: string
  supported: boolean
  reason?: string
  role: string
  env_vars?: string[]
  current?: string
}

const path = (database: string) =>
  `/api/v1/databases/${encodeURIComponent(database)}/links/login`

function AppLoginRow({ database, app }: { database: string; app: string }) {
  const { t } = useTranslation('databases')
  const key = ['database-link-login', database, app] as const
  const plan = useQuery({
    queryKey: key,
    queryFn: ({ signal }) =>
      apiRequest<LinkLogin>(
        `${path(database)}?app=${encodeURIComponent(app)}`,
        {
          method: 'GET',
          fallbackMessage: 'read database login failed',
          signal,
        },
      ),
  })
  const change = useApiMutation({
    fn: (undo: boolean) =>
      apiRequest<LinkLogin>(
        undo
          ? `${path(database)}?app=${encodeURIComponent(app)}`
          : path(database),
        {
          method: undo ? 'DELETE' : 'POST',
          body: undo ? undefined : { app },
          fallbackMessage: 'change database login failed',
        },
      ),
    invalidate: [[...key]],
    onError: (err) => {
      toast.add({
        title: t('appLogin.failed'),
        description: err.message,
        type: 'error',
      })
    },
  })
  if (plan.isError) {
    return (
      <li>
        <LoadError
          title={app}
          error={plan.error}
          onRetry={() => void plan.refetch()}
        />
      </li>
    )
  }
  const data = plan.data
  if (!data?.env_vars?.length) return null
  const own = !!data.current

  return (
    <li className="flex flex-wrap items-center justify-between gap-2 text-sm">
      <span className="min-w-0">
        <span className="font-medium">{app}</span>{' '}
        {own ? (
          <Badge variant="success">{data.current}</Badge>
        ) : (
          <Badge variant="warning">{t('appLogin.owner')}</Badge>
        )}
        {!own && !data.supported ? (
          <span className="block text-muted-foreground">{data.reason}</span>
        ) : null}
      </span>
      {own || data.supported ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={change.isPending}
          onClick={() => {
            change.mutate(own)
          }}
        >
          <KeyGlassIcon className="size-4.5" aria-hidden="true" />
          {own ? t('appLogin.undo') : t('appLogin.use')}
        </Button>
      ) : null}
    </li>
  )
}

export function DatabaseAppLogins({ database }: { database: string }) {
  const { t } = useTranslation('databases')
  const links = useDatabaseLinks(database)
  const apps = [...new Set((links.data ?? []).map((l) => l.app))]
  if (links.isError) {
    return (
      <LoadError
        title={t('appLogin.title')}
        error={links.error}
        onRetry={() => void links.refetch()}
      />
    )
  }
  if (apps.length === 0) return null
  return (
    <div className="space-y-2">
      <h3 className="text-sm font-medium">{t('appLogin.title')}</h3>
      <p className="text-sm text-muted-foreground">{t('appLogin.hint')}</p>
      <ul className="space-y-2">
        {apps.map((app) => (
          <AppLoginRow key={app} database={database} app={app} />
        ))}
      </ul>
    </div>
  )
}

// ref: 7f05a9e380e5
