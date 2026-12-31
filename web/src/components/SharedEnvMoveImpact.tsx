import { useQueries } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  fetchSharedEnvAll,
  sharedEnvKeys,
  type SharedEnvScope,
  type SharedEnvVar,
} from '../queries/sharedEnv'
import { diffSharedEnv, type SharedEnvLayer } from './sharedEnvImpactModel'

// What an app gains, loses or gets differently from shared variables if its
// project or environment changes. Names only, never values.
export function SharedEnvMoveImpact({
  before,
  after,
  ownKeys = [],
}: {
  before: SharedEnvLayer[]
  after: SharedEnvLayer[]
  ownKeys?: string[]
}) {
  const { t } = useTranslation('projectMove')
  const unique = new Map<string, { scope: SharedEnvScope; id: string }>()
  for (const layer of [...before, ...after]) {
    unique.set(`${layer.scope}:${layer.id}`, layer)
  }
  const names = [...unique.keys()]
  const results = useQueries({
    queries: [...unique.values()].map((layer) => ({
      queryKey: sharedEnvKeys.list(layer.scope, layer.id),
      queryFn: ({ signal }) => fetchSharedEnvAll(layer.scope, layer.id, signal),
    })),
  })

  if (results.some((r) => r.isError)) {
    return (
      <p className="text-sm text-muted-foreground">{t('envImpact.failed')}</p>
    )
  }
  if (results.some((r) => r.isPending)) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        {t('envImpact.loading')}
      </p>
    )
  }

  const vars = new Map<string, SharedEnvVar[]>()
  results.forEach((r, i) => vars.set(names[i] ?? '', r.data ?? []))
  const diff = diffSharedEnv(before, after, vars, ownKeys)
  const groups = (['added', 'removed', 'changed'] as const).filter(
    (g) => diff[g].length > 0,
  )

  if (groups.length === 0) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        {t('envImpact.none')}
      </p>
    )
  }
  return (
    <section
      aria-label={t('envImpact.title')}
      className="max-h-40 space-y-1.5 overflow-y-auto rounded-lg border border-border bg-muted/40 p-3 text-sm"
    >
      <h3 className="font-medium text-foreground">{t('envImpact.title')}</h3>
      {groups.map((group) => (
        <p key={group} className="break-words text-muted-foreground">
          <span className="text-foreground">
            {t(`envImpact.${group}`, { count: diff[group].length })}
          </span>{' '}
          <span className="font-mono text-xs">{diff[group].join(', ')}</span>
        </p>
      ))}
    </section>
  )
}

// ref: 09d1625ae171
