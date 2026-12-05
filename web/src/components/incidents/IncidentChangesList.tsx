import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { formatAbsoluteTime } from '@/lib/relativeTime'
import { useIncidentChanges } from '../../queries/incidents'
import type { IncidentChangeEntry } from '../../types/incident'

const PHASES = [
  { phase: 'before_impact', label: 'incidents.changes.before' },
  { phase: 'during_incident', label: 'incidents.changes.during' },
] as const

function Entry({ entry }: { entry: IncidentChangeEntry }) {
  const { t } = useTranslation('monitors')
  const meta = [entry.app, entry.actor, entry.status].filter(Boolean)
  return (
    <li className="flex flex-wrap items-baseline gap-x-2 text-xs">
      <time dateTime={entry.at} className="text-muted-foreground">
        {formatAbsoluteTime(entry.at)}
      </time>
      <Badge variant="outline">
        {t(`incidents.changes.kind.${entry.kind}`)}
      </Badge>
      <span className="min-w-0 break-words">{entry.summary}</span>
      {meta.length > 0 ? (
        <span className="text-muted-foreground">{meta.join(' / ')}</span>
      ) : null}
    </li>
  )
}

export function IncidentChangesList({ id }: { id: string }) {
  const { t } = useTranslation('monitors')
  const query = useIncidentChanges(id)
  if (query.isError) {
    return (
      <p role="alert" className="text-xs text-destructive">
        {t('incidents.changes.error', { message: query.error.message })}
      </p>
    )
  }
  if (!query.data) {
    return (
      <div role="status" aria-label={t('incidents.changes.loading')}>
        <Skeleton className="h-12 w-full" />
      </div>
    )
  }
  const data = query.data
  const entries = data.entries ?? []
  return (
    <section
      aria-label={t('incidents.changes.title')}
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <p className="text-xs text-muted-foreground">
        {t('incidents.changes.note')}
      </p>
      {data.truncated ? (
        <p className="text-xs text-tone-warning">
          {t('incidents.changes.truncated', {
            sources: (data.truncated_sources ?? []).join(', '),
          })}
        </p>
      ) : null}
      {!data.audit_included ? (
        <p className="text-xs text-muted-foreground">
          {t('incidents.changes.auditMissing')}
        </p>
      ) : null}
      {!data.alerts_included ? (
        <p className="text-xs text-muted-foreground">
          {t('incidents.changes.alertsMissing')}
        </p>
      ) : null}
      {PHASES.map(({ phase, label }) => {
        const rows = entries.filter((e) => e.phase === phase)
        return (
          <div key={phase} className="space-y-1">
            <h4 className="text-xs font-medium">{t(label)}</h4>
            {rows.length === 0 ? (
              <p className="text-xs text-muted-foreground">
                {t('incidents.changes.emptyPhase')}
              </p>
            ) : (
              <ol className="space-y-1 border-l border-border pl-3">
                {rows.map((e) => (
                  <Entry key={`${e.kind}-${e.ref}-${e.at}`} entry={e} />
                ))}
              </ol>
            )}
          </div>
        )
      })}
    </section>
  )
}

// ref: 006d7d81fa67
