import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { apiRequest } from '../../lib/apiRequest'
import type { AdvisorFinding } from '../../queries/databaseAdvisor'
import { useApiMutation } from '../../queries/useApiMutation'
import { Button } from '../ui/button'

interface Fix {
  id: string
  action: string
  schema: string
  index: string
  state: string
  error?: string
}

const fixesUrl = (database: string) =>
  `/api/v1/databases/${encodeURIComponent(database)}/index-fixes`
const fixesKey = (database: string) => ['index-fixes', database] as const

/** The request body for a finding, or null when it has no index change. */
function fixFor(finding: AdvisorFinding) {
  const [schema, ...rest] = (finding.object ?? '').split('.')
  const name = rest.join('.')
  if (!schema || !name) return null
  if (finding.kind === 'unused_index') {
    return { action: 'drop', schema, index: name }
  }
  const constraint = finding.evidence?.['constraint']
  if (finding.kind === 'missing_fk_index' && typeof constraint === 'string') {
    return { action: 'create', schema, table: name, constraint }
  }
  return null
}

export function IndexFixButton({
  database,
  finding,
}: {
  database: string
  finding: AdvisorFinding
}) {
  const { t } = useTranslation('indexFix')
  const [armed, setArmed] = useState(false)
  const run = useApiMutation({
    fn: (body: NonNullable<ReturnType<typeof fixFor>>) =>
      apiRequest<Fix>(fixesUrl(database), {
        method: 'POST',
        body,
        fallbackMessage: t('failed'),
      }),
    invalidate: [fixesKey(database)],
  })
  const fix = fixFor(finding)
  if (!fix) return null
  return (
    <div className="space-y-1">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={run.isPending || run.isSuccess}
        onClick={() => {
          if (armed) run.mutate(fix)
          else setArmed(true)
        }}
      >
        {run.isSuccess ? t('started') : armed ? t('confirm') : t(fix.action)}
      </Button>
      {run.error ? <ApiErrorAlert error={run.error} /> : null}
    </div>
  )
}

/** IndexFixHistory lists applied index changes, each with undo. */
export function IndexFixHistory({ database }: { database: string }) {
  const { t } = useTranslation('indexFix')
  const query = useQuery({
    queryKey: fixesKey(database),
    queryFn: ({ signal }) =>
      apiRequest<{ fixes: Fix[] }>(fixesUrl(database), {
        fallbackMessage: t('failed'),
        signal,
      }),
    retry: false,
    refetchInterval: (q) =>
      q.state.data?.fixes.some((f) => f.state === 'running') ? 3000 : false,
  })
  const undo = useApiMutation({
    fn: (id: string) =>
      apiRequest<Fix>(`${fixesUrl(database)}/${encodeURIComponent(id)}/undo`, {
        method: 'POST',
        fallbackMessage: t('failed'),
      }),
    invalidate: [fixesKey(database)],
  })
  const fixes = query.data?.fixes ?? []
  if (fixes.length === 0) return null
  return (
    <div className="space-y-2 text-sm">
      <p className="font-medium">{t('history')}</p>
      <ul className="divide-y divide-border">
        {fixes.map((f) => (
          <li key={f.id} className="flex flex-wrap items-center gap-2 py-1">
            <span className="font-mono break-all">
              {f.schema}.{f.index}
            </span>
            <span className="text-muted-foreground">
              {t(f.action)}: {t(`state.${f.state}`)} {f.error}
            </span>
            {f.state === 'succeeded' || f.state === 'failed' ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={undo.isPending}
                onClick={() => {
                  undo.mutate(f.id)
                }}
              >
                {t('undo')}
              </Button>
            ) : null}
          </li>
        ))}
      </ul>
      {undo.error ? <ApiErrorAlert error={undo.error} /> : null}
    </div>
  )
}

// ref: ec08a8d829bb
