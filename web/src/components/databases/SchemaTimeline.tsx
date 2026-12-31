import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { apiRequest } from '../../lib/apiRequest'
import { formatDateTime } from '../../lib/formatDate'

interface SchemaHistory {
  checked_at?: string
  changes: {
    at: string
    deploys: string[]
    changes: {
      object: string
      kind: string
      schema: string
      table?: string
      name: string
    }[]
  }[]
}

/** SchemaTimeline lists what changed in a SQL schema and which deploys came before. */
export function SchemaTimeline({ databaseName }: { databaseName: string }) {
  const { t } = useTranslation('schemaTimeline')
  const history = useQuery({
    queryKey: ['schema-history', databaseName],
    queryFn: () =>
      apiRequest<SchemaHistory>(
        `/api/v1/databases/${encodeURIComponent(databaseName)}/schema-history`,
        { method: 'GET', fallbackMessage: t('failed') },
      ),
    retry: false,
  })
  if (history.error && !history.data) {
    return (
      <LoadError error={history.error} onRetry={() => void history.refetch()} />
    )
  }
  if (!history.data) return null
  const { changes, checked_at: checked } = history.data

  return (
    <section className="space-y-2 rounded-md border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      {changes.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {checked
            ? t('none', { when: formatDateTime(checked) })
            : t('notRead')}
        </p>
      ) : (
        <ol className="max-h-96 space-y-3 overflow-y-auto">
          {changes.map((entry) => (
            <li key={entry.at} className="space-y-1">
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <span className="font-medium">{formatDateTime(entry.at)}</span>
                {entry.deploys.map((app) => (
                  <Badge key={app} variant="muted">
                    {t('deploy', { app })}
                  </Badge>
                ))}
              </div>
              <ul className="space-y-0.5 text-sm">
                {entry.changes.map((c) => (
                  <li
                    key={`${c.kind}-${c.object}-${c.table ?? ''}-${c.schema}-${c.name}`}
                    className={
                      c.kind === 'removed'
                        ? 'break-words text-destructive'
                        : 'break-words text-muted-foreground'
                    }
                  >
                    {t(`kind.${c.kind}`)} {t(`object.${c.object}`)}{' '}
                    <span className="font-mono">
                      {[c.schema, c.table, c.name].filter(Boolean).join('.')}
                    </span>
                  </li>
                ))}
              </ul>
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}

// ref: f573a8fa4904
