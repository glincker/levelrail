import { ApiError, readErrorMessage } from '../lib/apiError'
import { scheduledTaskKeys } from './scheduledTasks'
import { useApiMutation } from './useApiMutation'

interface CancelJobRunVars {
  appName: string
  taskId: string
  runId: string
}

// Stops a running scheduled job run (needs the root ability).
export function useCancelJobRun() {
  return useApiMutation<void, CancelJobRunVars>({
    fn: async ({ appName, taskId, runId }) => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/jobs/${encodeURIComponent(taskId)}/runs/${encodeURIComponent(runId)}/cancel`,
        { method: 'POST' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `cancel failed: ${res.status}`),
        )
      }
    },
    invalidate: (vars) => [scheduledTaskKeys.all(vars.appName)],
  })
}

// ref: a12ef108ae31
