import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type { PipelineTestReport } from '../types/pipelines'
import { Summary } from '@/components/ui/summary'

// All report text comes from the code under test, so it is rendered as plain text only.
export function PipelineTestReportPanel({
  report,
}: {
  report: PipelineTestReport
}) {
  const { t } = useTranslation('pipelines')
  const passed = Math.max(
    report.total - report.failed - report.errored - report.skipped,
    0,
  )

  const cov = report.coverage

  return (
    <section
      aria-label={t('testReport.title')}
      className="space-y-2 rounded-lg border border-border p-3 text-sm"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h4 className="font-semibold text-foreground">
          {t('testReport.title')}
        </h4>
        <Badge variant="outline">
          {t('testReport.total', { value: report.total })}
        </Badge>
        <Badge variant="outline">
          {t('testReport.passed', { value: passed })}
        </Badge>
        <Badge variant={report.failed > 0 ? 'destructive' : 'outline'}>
          {t('testReport.failed', { value: report.failed })}
        </Badge>
        <Badge variant={report.errored > 0 ? 'destructive' : 'outline'}>
          {t('testReport.errored', { value: report.errored })}
        </Badge>
        <Badge variant="outline">
          {t('testReport.skipped', { value: report.skipped })}
        </Badge>
      </div>
      {cov ? (
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <span className="font-medium text-foreground">
              {t('testReport.coverage')} {cov.percent.toFixed(1)}%
            </span>
            <span>
              {t('testReport.coverageLines', {
                covered: cov.lines_covered,
                total: cov.lines_total,
              })}
            </span>
            {cov.branches_total ? (
              <span>
                {t('testReport.coverageBranches', {
                  value: (
                    ((cov.branches_covered ?? 0) * 100) /
                    cov.branches_total
                  ).toFixed(1),
                })}
              </span>
            ) : null}
          </div>
          <progress
            aria-label={t('testReport.coverage')}
            max={100}
            value={Math.min(cov.percent, 100)}
            className="h-1.5 w-full overflow-hidden rounded-full bg-muted [&::-moz-progress-bar]:bg-primary [&::-webkit-progress-bar]:bg-muted [&::-webkit-progress-value]:bg-primary"
          />
        </div>
      ) : null}
      {report.muted?.length ? (
        <p className="text-xs break-words text-foreground">
          <Badge variant="muted">{t('testMute.badge')}</Badge>{' '}
          {t('testMute.report', { names: report.muted.join(', ') })}
        </p>
      ) : null}
      {report.truncated ? (
        <p className="text-xs text-muted-foreground">
          {t('testReport.truncated')}
        </p>
      ) : null}
      {report.warnings?.map((w, i) => (
        <p key={i} className="text-xs break-words text-muted-foreground">
          {w}
        </p>
      ))}
      {report.failures?.length ? (
        <ul className="divide-y divide-border">
          {report.failures.map((f, i) => (
            <li key={i} className="py-1.5">
              <details>
                <Summary className="break-words text-foreground">
                  {[f.class, f.name].filter(Boolean).join(' ')}
                </Summary>
                <pre className="mt-1 max-h-64 overflow-auto rounded bg-muted p-2 text-xs break-words whitespace-pre-wrap">
                  {[f.message, f.detail].filter(Boolean).join('\n') ||
                    t('testReport.noDetail')}
                </pre>
              </details>
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

// ref: 1049e4c6b951
