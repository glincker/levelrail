import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useJobRun } from '../queries/scheduledTasks'
import { JobStatusBadge } from './JobStatusBadge'
import { RunLogsDialog } from './JobRunsPanel'

// Live outcome of the run just started here, so "run now" leads to its output.
export default function StartedRunOutput({
  appName,
  taskId,
  runId,
}: {
  appName: string
  taskId: string
  runId: string
}) {
  const { t } = useTranslation('jobs')
  const { data } = useJobRun(appName, taskId, runId)
  if (!data?.status) return null
  return (
    <span role="status" className="inline-flex items-center gap-1">
      <JobStatusBadge status={data.status} />
      <RunLogsDialog
        appName={appName}
        run={data}
        trigger={
          <Button variant="ghost" size="sm">
            {t('run.viewOutput')}
          </Button>
        }
      />
    </span>
  )
}

// ref: 396da4f121ae
