import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, CircleDashedGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { buttonVariants } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { developerStartQueryOptions } from '../../queries/developerStart'
import { defaultInstallOS, installCommand } from '../cli/cliPlatform'

/** What an invited teammate still has to set up; progress comes from the server. */
export function DeveloperStart() {
  const { t } = useTranslation('developerStart')
  const { data, error, isPending } = useQuery(developerStartQueryOptions())

  if (isPending) return <ListSkeleton rows={4} />
  if (error || !data) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{t('loadError')}</AlertDescription>
      </Alert>
    )
  }
  return (
    <div className="mx-auto max-w-2xl space-y-4 p-4">
      <h1 className="text-xl font-semibold text-foreground">{t('title')}</h1>
      <ol className="space-y-3">
        {data.steps.map((step) => (
          <li
            key={step.id}
            data-done={step.done}
            className="space-y-2 rounded-lg border border-border bg-card p-4"
          >
            <h2 className="flex items-center gap-2 text-sm font-medium">
              {step.done ? (
                <CircleCheckGlassIcon
                  aria-label={t('done')}
                  className="size-5 text-tone-success"
                />
              ) : (
                <CircleDashedGlassIcon
                  aria-label={t('todo')}
                  className="size-5 text-muted-foreground"
                />
              )}
              {t(`steps.${step.id}`)}
            </h2>
            {step.id === 'cli' && !step.done ? (
              <CodeBlock
                label={t('install')}
                code={installCommand(defaultInstallOS())}
                wrap
              />
            ) : null}
            {step.id === 'apps' ? (
              data.apps.length === 0 ? (
                <p className="text-sm text-muted-foreground">{t('noApps')}</p>
              ) : (
                <ul className="space-y-1 text-sm">
                  {data.apps.map((app) => (
                    <li key={app.name} className="flex flex-wrap gap-x-3">
                      <Link
                        to="/apps/$name"
                        params={{ name: app.name }}
                        className="font-medium underline"
                      >
                        {app.name}
                      </Link>
                      {app.url ? (
                        <a
                          href={app.url}
                          target="_blank"
                          rel="noreferrer"
                          className="break-all text-muted-foreground underline"
                        >
                          {app.url}
                        </a>
                      ) : null}
                    </li>
                  ))}
                </ul>
              )
            ) : null}
            {step.command && !step.done ? (
              <CodeBlock label={t('run')} code={step.command} wrap />
            ) : null}
          </li>
        ))}
      </ol>
      <Link to="/" className={buttonVariants({ variant: 'outline' })}>
        {t('dashboard')}
      </Link>
    </div>
  )
}

// ref: edac7d28745e
