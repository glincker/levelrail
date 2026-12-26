import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { useRootAnswer } from '../../hooks/useIsRoot'
import { useGlobalEnvironments } from '../../queries/globalEnvironments'
import { useStaleSecrets, type StaleSecret } from '../../queries/staleSecrets'
import { LoadError } from '../LoadError'

const NAME = 'min-w-0 break-all font-mono text-sm hover:underline'

function SecretLink({
  secret,
  projectId,
  ownerName,
}: Readonly<{ secret: StaleSecret; projectId?: string; ownerName: string }>) {
  const label = `${ownerName}/${secret.key}`
  switch (secret.scope) {
    case 'app':
      return (
        <Link
          to="/apps/$name/environment"
          params={{ name: secret.owner }}
          className={NAME}
        >
          {label}
        </Link>
      )
    case 'project':
      return (
        <Link to="/projects/$id" params={{ id: secret.owner }} className={NAME}>
          {label}
        </Link>
      )
    case 'organization':
      return (
        <Link
          to="/organizations/$id"
          params={{ id: secret.owner }}
          className={NAME}
        >
          {label}
        </Link>
      )
    case 'environment':
      return projectId ? (
        <Link
          to="/projects/$id/environments/$envId"
          params={{ id: projectId, envId: secret.owner }}
          className={NAME}
        >
          {label}
        </Link>
      ) : (
        <Link to="/settings/environments" className={NAME}>
          {label}
        </Link>
      )
  }
}

export function StaleSecretsCard() {
  const { t } = useTranslation('secretRotation')
  const { root } = useRootAnswer()
  const query = useStaleSecrets(root === true)
  const items = query.data?.items ?? []
  const environments = useGlobalEnvironments(
    items.some((s) => s.scope === 'environment'),
  )
  if (root !== true) return null

  return (
    <div className="space-y-2">
      {query.data ? (
        <p className="text-sm text-muted-foreground">
          {t('stale.description', { days: query.data.max_age_days })}
        </p>
      ) : null}
      {query.isPending ? <Skeleton className="h-16 w-full" /> : null}
      {query.isError ? (
        <LoadError error={query.error} onRetry={() => void query.refetch()} />
      ) : null}
      {query.data && items.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('stale.empty')}</p>
      ) : null}
      {items.length > 0 ? (
        <ul className="max-h-96 divide-y divide-border overflow-y-auto rounded-lg border border-border">
          {items.map((s) => {
            const env =
              s.scope === 'environment'
                ? environments.data?.find((e) => e.id === s.owner)
                : undefined
            return (
              <li
                key={`${s.scope}/${s.owner}/${s.key}`}
                className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
              >
                <SecretLink
                  secret={s}
                  ownerName={env?.name ?? s.owner}
                  projectId={env?.project_id || undefined}
                />
                <span className="flex items-center gap-2 text-xs text-muted-foreground">
                  <Badge variant="outline">{t(`stale.scope.${s.scope}`)}</Badge>
                  {t('stale.age', { count: s.age_days })}
                </span>
              </li>
            )
          })}
        </ul>
      ) : null}
      {query.data && query.data.total > items.length ? (
        <p className="text-xs text-muted-foreground">
          {t('stale.cutOff', {
            shown: items.length,
            total: query.data.total,
          })}
        </p>
      ) : null}
    </div>
  )
}

// ref: f46768565887
