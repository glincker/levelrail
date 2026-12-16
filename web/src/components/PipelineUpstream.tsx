import { Link } from '@tanstack/react-router'
import { Trans } from 'react-i18next'
import type { PipelineRun } from '../types/pipelines'

// Only app pipelines have a run page to link to.
export function PipelineUpstream({ run }: { run: PipelineRun }) {
  const { upstream, app } = run
  if (!upstream) {
    return null
  }
  return (
    <Trans
      ns="pipelines"
      i18nKey="upstream.startedBy"
      values={{ name: upstream.pipeline }}
      components={{
        run: app ? (
          <Link
            to="/apps/$name/pipelines/runs/$runId"
            params={{ name: app, runId: upstream.run_id }}
            className="font-medium text-foreground underline underline-offset-2"
          />
        ) : (
          <span className="font-medium text-foreground" />
        ),
      }}
    />
  )
}

// ref: 4aa51b710d89
