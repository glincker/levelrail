import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon } from '@thesvg/ui-react'
import type { PipelineRunReport } from '../types/pipelines'

const PROVIDER_LABEL: Record<string, string> = {
  github: 'GitHub',
  gitlab: 'GitLab',
  gitea: 'Gitea',
  bitbucket: 'Bitbucket',
}

// PipelineReportLink says where a run's commit status went: a link to the
// commit on the forge, or the reason the post failed. A failed post never
// changes the run's own outcome.
export function PipelineReportLink({ report }: { report?: PipelineRunReport }) {
  const { t } = useTranslation('pipelines')
  if (!report || (!report.state && !report.warning)) {
    return <span className="text-muted-foreground">-</span>
  }
  const provider =
    PROVIDER_LABEL[report.provider ?? ''] ?? t('report.providerFallback')
  if (report.warning) {
    return (
      <span
        className="inline-flex items-center gap-1 text-amber-700 dark:text-amber-400"
        title={report.warning}
      >
        <CircleAlertGlassIcon
          className="size-5 text-tone-danger"
          aria-hidden="true"
        />
        {t('report.notReported', { provider })}
        <span className="sr-only">: {report.warning}</span>
      </span>
    )
  }
  if (!report.url) {
    return (
      <span className="text-muted-foreground">
        {t('report.reported', { provider })}
      </span>
    )
  }
  const state = report.state
    ? t(`report.state.${report.state}`, { defaultValue: report.state })
    : ''
  return (
    <a
      href={report.url}
      target="_blank"
      rel="noreferrer noopener"
      className="underline underline-offset-2"
    >
      {t('report.reportedState', { provider, state })}
    </a>
  )
}
