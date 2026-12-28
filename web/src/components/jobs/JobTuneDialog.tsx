import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import { formatDurationMs } from '@/lib/builderFormat'
import {
  useApplyJobTune,
  useJobHealth,
  type JobHealthChange,
  type JobHealthRow,
  type JobTuneItem,
  type JobTuneResult,
} from '../../queries/jobHealth'

export default function JobTuneDialog({
  app,
  onClose,
}: {
  app: string
  onClose: () => void
}) {
  const { t } = useTranslation('jobHealth')
  const { data, isLoading, error } = useJobHealth(app)
  const apply = useApplyJobTune()
  const [results, setResults] = useState<Record<string, JobTuneResult>>({})
  const rows = (data?.jobs ?? []).filter(
    (j) => j.finding || j.error || results[j.job_id] !== undefined,
  )

  function send(item: JobTuneItem, run: boolean) {
    apply.mutate(
      { items: [item], run },
      {
        onSuccess: (res) => {
          const first = res.results[0]
          if (first) setResults((r) => ({ ...r, [item.job_id]: first }))
        },
      },
    )
  }

  function value(row: JobHealthRow, change: JobHealthChange, raw: string) {
    if (change.field === 'concurrency_policy') {
      return t(`policy.${raw || 'allow'}`, { defaultValue: raw })
    }
    if (change.field === 'memory_limit_mb') return t('mib', { value: raw })
    if (raw === '0') {
      return change.field === 'timeout_seconds'
        ? t('defaultTimeout', {
            value: formatDurationMs(row.effective_timeout_seconds * 1000),
          })
        : t('off')
    }
    return formatDurationMs(Number(raw) * 1000)
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={app ? t('dialogTitleApp', { app }) : t('dialogTitleAll')}
      subtitle={t('dialogSubtitle', { count: data?.min_runs ?? 0 })}
    >
      {isLoading ? (
        <p className="text-sm text-muted-foreground">{t('loading')}</p>
      ) : error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('allFit')}</p>
      ) : (
        <ul className="grid gap-3">
          {rows.map((row) => {
            const result = results[row.job_id]
            const change = row.change
            return (
              <li
                key={row.job_id}
                className="grid min-w-0 gap-1.5 rounded-md border border-border p-3"
              >
                <TruncatedText
                  text={app ? row.name : `${row.app} / ${row.name}`}
                  className="text-sm font-medium text-foreground"
                />
                {row.error ? (
                  <p className="text-sm text-destructive">{t('rowFailed')}</p>
                ) : null}
                {row.finding ? (
                  <p className="text-sm text-foreground">
                    {t(`finding.${row.finding}`, {
                      timeouts: row.timeouts,
                      kills: row.memory_kills,
                      overlaps: row.overlaps,
                      percent: row.slower_percent ?? 0,
                      median: formatDurationMs(row.median_ms),
                      longest: formatDurationMs(row.longest_ms),
                    })}
                  </p>
                ) : null}
                {row.note ? (
                  <p className="text-xs text-muted-foreground">
                    {t(`note.${row.note}`)}
                  </p>
                ) : null}
                <p className="text-xs text-muted-foreground">
                  {t('basis', {
                    count: row.runs,
                    since: row.from ? formatDateTime(new Date(row.from)) : '-',
                    p95: formatDurationMs(row.p95_ms),
                  })}
                </p>
                {change && !result ? (
                  <p className="font-mono text-xs text-foreground">
                    {t(`field.${change.field}`)}:{' '}
                    {value(row, change, change.from)} {'->'}{' '}
                    {value(row, change, change.to)}
                  </p>
                ) : null}
                {change && row.declared ? (
                  <p className="text-xs text-muted-foreground">
                    {t('declared')}
                  </p>
                ) : null}
                {change && row.plan_hash && !result ? (
                  <div className="flex flex-wrap gap-2">
                    {[false, true].map((run) => (
                      <Button
                        key={String(run)}
                        type="button"
                        size="sm"
                        variant={run ? 'outline' : 'default'}
                        disabled={apply.isPending}
                        onClick={() =>
                          send(
                            {
                              app: row.app,
                              job_id: row.job_id,
                              ...change,
                              plan_hash: row.plan_hash ?? '',
                            },
                            run,
                          )
                        }
                      >
                        {run ? t('applyAndRun') : t('apply')}
                      </Button>
                    ))}
                  </div>
                ) : null}
                {result ? (
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="text-xs text-foreground" role="status">
                      {t(`status.${result.status}`)}
                      {result.run_started ? ` ${t('runStarted')}` : ''}
                      {result.message ? ` ${result.message}` : ''}
                    </p>
                    {result.status === 'applied' && result.undo_hash ? (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={apply.isPending}
                        onClick={() =>
                          send(
                            {
                              app: result.app,
                              job_id: result.job_id,
                              field: result.field,
                              from: result.to,
                              to: result.from,
                              plan_hash: result.undo_hash ?? '',
                            },
                            false,
                          )
                        }
                      >
                        {t('undo')}
                      </Button>
                    ) : null}
                  </div>
                ) : null}
              </li>
            )
          })}
        </ul>
      )}
      {data?.truncated ? (
        <p className="mt-3 text-xs text-muted-foreground">{t('truncated')}</p>
      ) : null}
      {apply.error ? (
        <p role="alert" className="mt-3 text-sm text-destructive">
          {apply.error.message}
        </p>
      ) : null}
    </ModalShell>
  )
}

// ref: 4f618e9dd722
