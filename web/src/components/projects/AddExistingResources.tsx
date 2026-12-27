import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { appListQueryOptions, useSetAppProject } from '../../queries/apps'
import {
  databaseListQueryOptions,
  useSetDatabaseProject,
} from '../../queries/databases'
import { LoadError } from '../LoadError'

/** Apps and databases with no project, each movable into this one. */
export function AddExistingResources({
  projectId,
}: Readonly<{ projectId: string }>) {
  const { t } = useTranslation('projectMove')
  const { can } = useAbilities()
  const apps = useQuery(appListQueryOptions())
  const databases = useQuery(databaseListQueryOptions())
  const moveApp = useSetAppProject()
  const moveDatabase = useSetDatabaseProject()

  const loose = [
    ...(apps.data ?? [])
      .filter((a) => !a.project_id)
      .map((a) => ({ kind: 'app' as const, name: a.name })),
    ...(databases.data ?? [])
      .filter((d) => !d.project_id)
      .map((d) => ({ kind: 'database' as const, name: d.name })),
  ]
  if (!can('write')) return null
  const failed = [apps, databases].filter((q) => q.isError && !q.data)
  if (failed.length > 0)
    return (
      <div className="w-full max-w-md text-left">
        <LoadError
          title={t('existing.title')}
          error={failed[0]?.error}
          onRetry={() => failed.forEach((q) => void q.refetch())}
        />
      </div>
    )
  if (loose.length === 0) return null
  const pending = moveApp.isPending || moveDatabase.isPending

  return (
    <div className="w-full max-w-md space-y-2 text-left">
      <p className="text-sm font-medium text-foreground">
        {t('existing.title')}
      </p>
      <ul
        aria-label={t('existing.title')}
        className="max-h-48 overflow-y-auto rounded-md border border-border"
      >
        {loose.map((r) => (
          <li
            key={`${r.kind}:${r.name}`}
            className="flex items-center gap-2 px-2 py-1 text-sm"
          >
            <span className="min-w-0 flex-1 font-mono text-xs break-all">
              {r.name}
            </span>
            <span className="text-xs text-muted-foreground">
              {t(`existing.kind.${r.kind}`)}
            </span>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={pending}
              aria-label={t('existing.moveLabel', { name: r.name })}
              onClick={() => {
                const move = r.kind === 'app' ? moveApp : moveDatabase
                move.mutate({ name: r.name, projectId })
              }}
            >
              {t('existing.move')}
            </Button>
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: 19840204f786
