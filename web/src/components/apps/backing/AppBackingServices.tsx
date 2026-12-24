import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { DatabaseGlassIcon, UploadGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { useAppConnections } from '../../../queries/appConnections'
import { QuickDatabaseButton } from '../../QuickDatabaseButton'
import type { AppDetail } from '../../../types/appDetail'

// Overview strip: what the app is wired to and how to add more.
export function AppBackingServices({ app }: Readonly<{ app: AppDetail }>) {
  const { t } = useTranslation('appServices')
  const { data: connections = [] } = useAppConnections(app.name)
  const attached = app.database_attachment
  const databases = [
    ...(attached
      ? [{ name: attached.database_name, envVar: attached.env_var }]
      : []),
    ...connections.map((c) => ({ name: c.database_name, envVar: c.env_var })),
  ]

  return (
    <section
      aria-label={t('backing.title')}
      className="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-card px-3 py-2"
    >
      <p className="text-sm font-medium">{t('backing.title')}</p>
      {databases.map((d) => (
        <Link
          key={d.envVar}
          to="/databases/$name/overview"
          params={{ name: d.name }}
          className={buttonVariants({ variant: 'ghost', size: 'sm' })}
        >
          <DatabaseGlassIcon className="size-5" aria-hidden="true" />
          {d.name}
          <code className="font-mono text-xs text-muted-foreground">
            {d.envVar}
          </code>
        </Link>
      ))}
      <div className="ml-auto flex flex-wrap items-center gap-2">
        <QuickDatabaseButton app={app} link="connection" />
        <Link
          to="/apps/$name/integrations"
          params={{ name: app.name }}
          className={buttonVariants({ variant: 'ghost', size: 'sm' })}
        >
          <UploadGlassIcon className="size-5" aria-hidden="true" />
          {app.storage_target_id
            ? t('backing.manage')
            : t('backing.addStorage')}
        </Link>
      </div>
    </section>
  )
}

// ref: 2b905f271843
