import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { appListQueryOptions } from '../../queries/apps'
import { databaseListQueryOptions } from '../../queries/databases'
import { environmentListQueryOptions } from '../../queries/environments'
import { projectEnvQueryOptions } from '../../queries/projectEnv'

// A label-only delete still cascades the project's environments and settings server side.
export function ProjectDeleteImpact({ id }: Readonly<{ id: string }>) {
  const { t } = useTranslation('projectMove')
  const environments = useQuery(environmentListQueryOptions(id))
  const env = useQuery(projectEnvQueryOptions(id))
  const apps = useQuery(appListQueryOptions())
  const databases = useQuery(databaseListQueryOptions())
  const queries = [environments, env, apps, databases]

  if (queries.some((q) => q.isError)) {
    return (
      <LoadError
        title={t('deleteImpact.failed')}
        error={queries.find((q) => q.isError)?.error}
        onRetry={() => {
          for (const q of queries) if (q.isError) void q.refetch()
        }}
      />
    )
  }
  if (queries.some((q) => q.isPending)) {
    return (
      <p className="text-sm text-muted-foreground" aria-live="polite">
        {t('deleteImpact.loading')}
      </p>
    )
  }

  const envNames = (environments.data ?? []).map((e) => e.name)
  const variables = Object.keys(env.data ?? {}).length
  const kept = [...(apps.data ?? []), ...(databases.data ?? [])]
    .filter((r) => r.project_id === id)
    .map((r) => r.name)

  return (
    <ul
      aria-label={t('deleteImpact.label')}
      className="max-h-40 space-y-1 overflow-y-auto rounded-md border border-border p-2 text-sm break-words"
    >
      {envNames.length > 0 ? (
        <li>
          {t('deleteImpact.environments', { names: envNames.join(', ') })}
        </li>
      ) : null}
      {variables > 0 ? (
        <li>{t('deleteImpact.variables', { total: variables })}</li>
      ) : null}
      <li>{t('deleteImpact.settings')}</li>
      {kept.length > 0 ? (
        <li className="text-muted-foreground">
          {t('deleteImpact.kept', { names: kept.join(', ') })}
        </li>
      ) : null}
    </ul>
  )
}

// ref: 53192e59fac2
