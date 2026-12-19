// POST /api/v1/apps/{name}/volumes/{volume}/grow and /wipe (internal/api/volume_wipe.go).
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { StepUpScope } from './envProtection'

export const volumeWipeStepUp = (app: string): StepUpScope => ({
  action: 'manage',
  app: `volume-wipe:${app}`,
})

async function post(url: string, body: unknown): Promise<void> {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `volume request failed: ${res.status}`),
    )
  }
}

const volumePath = (app: string, volume: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/volumes/${encodeURIComponent(volume)}`

const usageKey = ['storage', 'volume-usage']

export function useGrowVolume(app: string, volume: string) {
  return useApiMutation<void, { size: string }>({
    fn: (input) => post(`${volumePath(app, volume)}/grow`, input),
    invalidate: [],
  })
}

export function useWipeVolume(app: string, volume: string) {
  return useApiMutation<void, { confirm_name: string }>({
    fn: (input) => post(`${volumePath(app, volume)}/wipe`, input),
    invalidate: [usageKey],
  })
}
