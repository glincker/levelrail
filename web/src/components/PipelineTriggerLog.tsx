import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Badge } from '@/components/ui/badge'
import { usePipelineTriggers } from '../queries/pipelines'
import type { PipelineTriggerDecision } from '../types/pipelines'
import type { BadgeVariant } from '../lib/pipelineStatus'
import { formatDateTime } from '@/lib/formatDate'

const DECISION_VARIANT: Record<
  PipelineTriggerDecision['decision'],
  BadgeVariant
> = {
  started: 'success',
  held: 'warning',
  skipped: 'muted',
  failed: 'destructive',
}

// Why recent pushes, tags, and pull requests did or did not start a run, so
// "my push did nothing" has an answer without reading server logs.
export function PipelineTriggerLog({ appName }: { appName: string }) {
  const { t } = useTranslation('pipelines')
  const { data, error } = usePipelineTriggers(appName)
  if (error || !data || data.length === 0) {
    return null
  }
  return (
    <section className="rounded-lg border border-border p-4">
      <h2 className="text-sm font-semibold text-foreground">
        {t('triggerLog.title')}
      </h2>
      <p className="mt-1 text-xs text-muted-foreground">
        {t('triggerLog.hint')}
      </p>
      <ul className="mt-3 divide-y divide-border text-sm">
        {data.map((d) => (
          <li key={d.id} className="flex flex-wrap items-center gap-2 py-1.5">
            <Badge variant={DECISION_VARIANT[d.decision]}>{d.decision}</Badge>
            <span className="text-xs text-muted-foreground">
              {d.event.replace('_', ' ')}
              {d.pipeline ? ` / ${d.pipeline}` : ''}
            </span>
            <span className="min-w-48 flex-1 text-foreground">{d.reason}</span>
            {d.run_id ? (
              <Link
                to="/apps/$name/pipelines/runs/$runId"
                params={{ name: appName, runId: d.run_id }}
                className="text-xs underline underline-offset-2"
              >
                {t('triggerLog.view')}
              </Link>
            ) : null}
            <time
              dateTime={d.created_at}
              className="text-xs tabular-nums text-muted-foreground"
            >
              {formatDateTime(new Date(d.created_at))}
            </time>
          </li>
        ))}
      </ul>
    </section>
  )
}
