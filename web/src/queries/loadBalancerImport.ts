// POST /api/v1/apps/{name}/loadbalancer/import: body is an app.yaml document.
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appLoadBalancerKeys } from './appLoadBalancer'

export function useImportLoadBalancer(appName: string) {
  return useApiMutation<void, { yaml: string; service: string }, ApiError>({
    meta: { errorToast: false },
    fn: async ({ yaml, service }) => {
      const qs = service === '' ? '' : `?service=${encodeURIComponent(service)}`
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/loadbalancer/import${qs}`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/yaml' },
          body: yaml,
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `import failed: ${String(res.status)}`),
        )
      }
    },
    invalidate: [appLoadBalancerKeys.detail(appName)],
  })
}

// ref: b64b021ac6e7
