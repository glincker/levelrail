import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type { PipelineTestReport } from '../types/pipelines'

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
                <summary className="cursor-pointer break-words text-foreground">
                  {[f.class, f.name].filter(Boolean).join(' ')}
                </summary>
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
