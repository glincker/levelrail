import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { LoadError } from '@/components/LoadError'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useAppListOptional } from '../../queries/apps'
import {
  useConnectDatabaseApp,
  useDatabaseLinks,
} from '../../queries/databaseLinks'
import { AppLogo } from '../apps/AppMetaChips'
import { ClipReveal } from '@/components/ui/ClipReveal'

const COLLAPSED_CANDIDATES = 6

export function DatabaseLinkChips({ database }: { database: string }) {
  const { t } = useTranslation('databases')
  const [showAll, setShowAll] = useState(false)
  const links = useDatabaseLinks(database)
  const apps = useAppListOptional()
  const connect = useConnectDatabaseApp(database)

  const images = new Map((apps.data ?? []).map((a) => [a.name, a.image]))
  const linked = new Set((links.data ?? []).map((l) => l.app))
  const candidates = (apps.data ?? []).filter((a) => !linked.has(a.name))
  const shown = showAll ? candidates : candidates.slice(0, COLLAPSED_CANDIDATES)
  const hidden = candidates.length - shown.length

  function link(app: string) {
    connect.mutate(
      { app },
      {
        onSuccess: (result) =>
          toast.add({
            title: t('links.toastConnected'),
            description: t('links.toastConnectedBody', {
              app,
              envVar: result.env_var,
            }),
            type: 'success',
          }),
        onError: (error) =>
          toast.add({
            title: t('links.toastFailed'),
            description: error.message,
            type: 'error',
          }),
      },
    )
  }

  return (
    <div className="space-y-3">
      {links.isError ? (
        <LoadError
          title={t('links.loadFailed')}
          error={links.error}
          onRetry={() => void links.refetch()}
        />
      ) : links.data && links.data.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('links.empty')}</p>
      ) : (
        <ul className="flex flex-wrap gap-2">
          {(links.data ?? []).map((l) => (
            <li
              key={l.app}
              className="flex min-w-0 items-center gap-2 rounded-lg border bg-card py-1 pr-2.5 pl-1 text-sm"
            >
              <AppLogo image={images.get(l.app) ?? ''} />
              <span className="flex min-w-0 flex-col">
                <Link
                  to="/apps/$name"
                  params={{ name: l.app }}
                  className="truncate font-medium hover:underline"
                >
                  {l.app}
                </Link>
                <code className="truncate font-mono text-xs text-muted-foreground">
                  <ClipReveal text={t('links.envVar')} />
                  {l.env_var}
                </code>
              </span>
            </li>
          ))}
        </ul>
      )}
      {candidates.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('links.noApps')}</p>
      ) : (
        <div
          role="group"
          aria-label={t('links.appLabel')}
          className="flex flex-wrap items-center gap-2"
        >
          {shown.map((a) => (
            <Button
              key={a.name}
              type="button"
              variant="outline"
              size="sm"
              writeAction
              className="h-10 gap-1.5 border-dashed pl-1"
              disabled={connect.isPending}
              aria-label={t('links.connectApp', { app: a.name })}
              onClick={() => link(a.name)}
            >
              <AppLogo image={a.image} />
              <span className="max-w-40 truncate">
                <ClipReveal text={a.name} />
                {a.name}
              </span>
              <PlusGlassIcon className="size-4" aria-hidden="true" />
            </Button>
          ))}
          {hidden > 0 ? (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => setShowAll(true)}
            >
              {t('links.showMore', { count: hidden })}
            </Button>
          ) : null}
        </div>
      )}
    </div>
  )
}

// ref: 9805713eb7f3
