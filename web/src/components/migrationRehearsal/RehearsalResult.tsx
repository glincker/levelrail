import { useTranslation } from 'react-i18next'
import { StatusBadge } from '@/components/ui/status-badge'
import { CodeBlock } from '@/components/ui/code-block'
import type { Tone } from '@/components/kit/tone'
import { formatDuration } from '@/lib/goDuration'
import { formatRelativeTime } from '@/lib/relativeTime'
import type {
  MigrationRehearsal,
  RehearsalStatus,
} from '../../queries/migrationRehearsal'
import { SchemaDiffResult } from '../databases/home/SchemaDiffResult'

const TONE: Record<RehearsalStatus, Tone> = {
  copying: 'info',
  running: 'info',
  passed: 'success',
  failed: 'danger',
  error: 'warning',
}

/** RehearsalResult shows one run: the outcome, why it failed, its output and what it changed. */
export function RehearsalResult({
  run,
}: Readonly<{ run: MigrationRehearsal }>) {
  const { t, i18n } = useTranslation('migrationRehearsal')
  const finished = Boolean(run.finished_at)
  return (
    <div className="space-y-3">
      <div
        className="flex flex-wrap items-center gap-2 text-sm"
        role="status"
        aria-live="polite"
      >
        <StatusBadge
          tone={TONE[run.status]}
          label={t(`status.${run.status}`)}
        />
        {run.duration_ms > 0 ? (
          <span className="tabular-nums">
            {formatDuration(run.duration_ms, i18n.language)}
          </span>
        ) : null}
        <span className="break-all text-muted-foreground">{run.image}</span>
      </div>
      {run.reason ? <p className="text-sm break-words">{run.reason}</p> : null}
      {run.details_hidden ? (
        <p className="text-sm text-muted-foreground">{t('hidden')}</p>
      ) : null}
      {run.backup_started_at ? (
        <p className="text-xs text-muted-foreground">
          {t('boot.taken', {
            when: formatRelativeTime(run.backup_started_at),
          })}
        </p>
      ) : null}
      {run.health ? (
        <p className="text-sm break-words">
          {t('boot.health', { detail: run.health })}
        </p>
      ) : null}
      {finished && run.copy_mode.endsWith('anonymized') ? (
        <p className="text-xs text-muted-foreground">{t('masked')}</p>
      ) : null}
      {run.output ? (
        <CodeBlock label={t('output')} code={run.output} maxHeight="md" />
      ) : null}
      {run.schema_diff ? <SchemaDiffResult result={run.schema_diff} /> : null}
      {run.status === 'passed' && !run.backup_id ? (
        <p className="text-xs text-muted-foreground">{t('timeHint')}</p>
      ) : null}
    </div>
  )
}
