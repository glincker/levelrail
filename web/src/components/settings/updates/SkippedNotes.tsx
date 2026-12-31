import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { selfUpgradePlanQueryOptions } from '../../../queries/selfUpgrade'
import { ReleaseNotes } from '../ReleaseNotes'

// Lists every release between the running version and the newest one, with
// breaking changes first so nothing is missed when several versions are skipped.
export function SkippedNotes() {
  const { t } = useTranslation('updates')
  const plan = useQuery(selfUpgradePlanQueryOptions(''))
  if (plan.isPending) {
    return (
      <p className="text-sm text-muted-foreground">{t('skipped.loading')}</p>
    )
  }
  if (plan.isError && !plan.data) {
    return <LoadError error={plan.error} onRetry={() => void plan.refetch()} />
  }
  const skipped = plan.data?.skipped ?? []
  if (skipped.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('skipped.none')}</p>
  }
  return (
    <ol className="space-y-3">
      {skipped.map((r) => (
        <li key={r.version} className="rounded-md border border-border p-3">
          <p className="text-sm font-medium">{r.version}</p>
          {r.breaking.length > 0 ? (
            <div className="mt-2">
              <p className="text-xs font-medium uppercase text-destructive">
                {t('skipped.breaking')}
              </p>
              <ul className="list-disc pl-5 text-sm">
                {r.breaking.map((b) => (
                  <li key={b.id}>{b.summary}</li>
                ))}
              </ul>
            </div>
          ) : null}
          {r.notes ? (
            <div className="mt-2 max-h-72 overflow-y-auto text-sm text-muted-foreground">
              <ReleaseNotes markdown={r.notes} />
            </div>
          ) : null}
        </li>
      ))}
    </ol>
  )
}
