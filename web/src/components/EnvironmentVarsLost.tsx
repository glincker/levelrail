import { useTranslation } from 'react-i18next'
import { useSharedEnvAll } from '../queries/sharedEnv'

// Deleting an environment also deletes its shared variables; names only.
export function EnvironmentVarsLost({ id }: { id: string }) {
  const { t } = useTranslation('projectMove')
  const { data } = useSharedEnvAll('environment', id)
  const keys = (data ?? []).map((v) => v.key).sort()
  if (keys.length === 0) return null
  return (
    <div className="max-h-32 overflow-y-auto text-sm break-words" role="status">
      <span className="text-foreground">
        {t('envImpact.lost', { count: keys.length })}
      </span>{' '}
      <span className="font-mono text-xs text-muted-foreground">
        {keys.join(', ')}
      </span>
    </div>
  )
}

// ref: 5cd99630bb6d
