import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import { LoadError } from '../LoadError'
import { databaseListQueryOptions } from '../../queries/databases'
import { useDatabaseSleepActions } from '../../queries/databaseSleep'

function Row({ name }: { name: string }) {
  const { t } = useTranslation('databases')
  const { wake } = useDatabaseSleepActions(name)
  return (
    <li className="flex items-center justify-between gap-3 py-1.5">
      <span className="flex min-w-0 items-center gap-2">
        <Link
          to="/databases/$name/overview"
          params={{ name }}
          className="truncate text-sm text-foreground hover:underline"
        >
          {name}
        </Link>
        <span className="text-xs text-muted-foreground">
          {t('sleep.state.asleep')}
        </span>
      </span>
      <RoleGate ability="deploy">
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-label={t('sleep.wakeNamed', { name })}
          disabled={wake.isPending}
          onClick={() =>
            wake.mutate(undefined, {
              onError: (error) => {
                toast.add({ title: error.message, type: 'error' })
              },
            })
          }
        >
          {t('sleep.wake')}
        </Button>
      </RoleGate>
    </li>
  )
}

/** SleepingDatabaseList names the databases asleep now, nothing when none are. */
export function SleepingDatabaseList() {
  const { t } = useTranslation('databases')
  const { data, isError, error, refetch } = useQuery(databaseListQueryOptions())
  if (isError && !data) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  const asleep = Array.isArray(data) ? data.filter((d) => d.sleeping) : []
  if (asleep.length === 0) return null
  return (
    <section aria-label={t('sleep.listTitle')} className="space-y-1">
      <h4 className="text-xs font-medium text-muted-foreground uppercase">
        {t('sleep.listTitle')}
      </h4>
      <ul className="max-h-48 divide-y divide-border overflow-y-auto">
        {asleep.map((d) => (
          <Row key={d.name} name={d.name} />
        ))}
      </ul>
    </section>
  )
}

// ref: 7edad52da56f
