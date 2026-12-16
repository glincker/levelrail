import { Link } from '@tanstack/react-router'
import { Trans, useTranslation } from 'react-i18next'
import type { PipelineRun } from '../types/pipelines'

// linked is off where the caller already sits inside a clickable row.
export function PipelineUpstream({
  run,
  linked = true,
}: {
  run: PipelineRun
  linked?: boolean
}) {
  const { t } = useTranslation('pipelines')
  const { upstream, alert, app } = run
  if (alert) {
    return <>{t('upstream.alert', { rule: alert.rule })}</>
  }
  if (!upstream) {
    return null
  }
  const style = 'font-medium text-foreground underline underline-offset-2'
  // A chain stays with one owner, so the upstream run shares this run's scope.
  let target = <span className="font-medium text-foreground" />
  if (linked && app) {
    target = (
      <Link
        to="/apps/$name/pipelines/runs/$runId"
        params={{ name: app, runId: upstream.run_id }}
        className={style}
      />
    )
  } else if (linked && (run.scope === 'instance' || run.project)) {
    target = (
      <Link
        to="/pipelines"
        search={{ run: upstream.run_id, project: run.project || undefined }}
        className={style}
      />
    )
  }
  return (
    <Trans
      ns="pipelines"
      i18nKey="upstream.startedBy"
      values={{ name: upstream.pipeline }}
      components={{ run: target }}
    />
  )
}

// ref: 4aa51b710d89
