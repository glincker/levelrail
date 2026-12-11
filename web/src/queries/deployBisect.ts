import { useQuery } from '@tanstack/react-query'
import type { DeployBisect } from '../types/deployBisect'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface BisectMarks {
  good: string[]
  bad: string[]
  skip: string[]
}

export function bisectSearch(marks: BisectMarks): string {
  const q = new URLSearchParams()
  for (const key of ['good', 'bad', 'skip'] as const) {
    for (const id of marks[key]) q.append(key, id)
  }
  return q.toString()
}

export function useDeployBisect(appName: string, marks: BisectMarks) {
  const search = bisectSearch(marks)
  return useQuery({
    queryKey: [...appKeys.detail(appName), 'deploy-bisect', search],
    enabled: marks.good.length > 0 && marks.bad.length > 0,
    retry: false,
    queryFn: async () => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/deploys/bisect?${search}`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `bisect failed: ${res.status}`),
        )
      }
      return (await res.json()) as DeployBisect
    },
  })
}

// ref: ff0f6a299050
