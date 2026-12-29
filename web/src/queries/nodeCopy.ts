// Reads and writes for copying one server's settings onto another, over the
// per-setting node routes.
import { useQuery } from '@tanstack/react-query'
import {
  copyChanges,
  planCopy,
  type CopyableSettings,
  type CopySection,
} from '../components/nodes/nodeCopyPlan'
import { apiRequest } from '../lib/apiRequest'
import {
  fetchNodeLabels,
  fetchNodeTaints,
  nodeMoveKeys,
  putNodeLabels,
  putNodeTaints,
} from './nodeMoves'
import type { NodeReservations } from './nodeReservations'
import { fetchNodeThresholds, nodeThresholdKeys } from './nodeThresholds'
import { placementDecisionKeys } from './placementDecision'
import { useApiMutation } from './useApiMutation'

const reservationsPath = (id: string) =>
  `/api/v1/nodes/${encodeURIComponent(id)}/reservations`

export const nodeCopyKeys = {
  settings: (id: string) => ['node-copy', id] as const,
}

export async function fetchCopyableSettings(
  id: string,
  signal?: AbortSignal,
): Promise<CopyableSettings> {
  const [labels, taints, thresholds, reserved] = await Promise.all([
    fetchNodeLabels(id),
    fetchNodeTaints(id),
    fetchNodeThresholds(id),
    apiRequest<NodeReservations>(reservationsPath(id), {
      fallbackMessage: 'fetch reserved room failed',
      signal,
    }),
  ])
  return {
    labels,
    taints,
    thresholds: thresholds.override,
    reservations: reserved.reservations ?? [],
  }
}

export function useCopyableSettings(id: string) {
  return useQuery({
    queryKey: nodeCopyKeys.settings(id),
    queryFn: ({ signal }) => fetchCopyableSettings(id, signal),
    enabled: id !== '',
    retry: false,
    gcTime: 0,
  })
}

export interface CopyFailure {
  section: CopySection
  message: string
}

export interface CopyOutcome {
  copied: number
  failures: CopyFailure[]
}

// Both sides are read again here so a change made while the dialog was open is not overwritten.
export async function applyCopy(
  sourceId: string,
  targetId: string,
  opts: { includeTaints: boolean; targetBusy: boolean },
): Promise<CopyOutcome> {
  const [source, target] = await Promise.all([
    fetchCopyableSettings(sourceId),
    fetchCopyableSettings(targetId),
  ])
  const plan = planCopy(source, target, opts)
  const outcome: CopyOutcome = { copied: copyChanges(plan), failures: [] }

  async function run(section: CopySection, write: () => Promise<unknown>) {
    try {
      await write()
    } catch (err) {
      outcome.copied -= plan.rows.filter(
        (r) => r.section === section && !r.skip,
      ).length
      outcome.failures.push({
        section,
        message: err instanceof Error ? err.message : String(err),
      })
    }
  }

  const { labels, taints, thresholds, reservations } = plan
  if (labels) {
    await run('labels', () => putNodeLabels(targetId, labels))
  }
  if (thresholds) {
    await run('thresholds', () =>
      apiRequest(`/api/v1/nodes/${encodeURIComponent(targetId)}/thresholds`, {
        method: 'PUT',
        body: thresholds,
        fallbackMessage: 'save thresholds failed',
      }),
    )
  }
  if (reservations.length > 0) {
    await run('reservations', async () => {
      for (const r of reservations) {
        await apiRequest(
          `${reservationsPath(targetId)}/${encodeURIComponent(r.purpose)}`,
          {
            method: 'PUT',
            body: { cpu_milli: r.cpu_milli, memory_bytes: r.memory_bytes },
            fallbackMessage: 'reserve room failed',
          },
        )
      }
    })
  }
  if (taints) {
    await run('taints', () => putNodeTaints(targetId, taints))
  }
  return outcome
}

export function useCopyNodeSettings(targetId: string) {
  return useApiMutation<
    CopyOutcome,
    { sourceId: string; includeTaints: boolean; targetBusy: boolean }
  >({
    fn: ({ sourceId, ...opts }) => applyCopy(sourceId, targetId, opts),
    invalidate: [
      nodeCopyKeys.settings(targetId),
      nodeMoveKeys.labels(targetId),
      nodeMoveKeys.taints(targetId),
      nodeThresholdKeys.detail(targetId),
      ['nodes', targetId, 'reservations'],
      placementDecisionKeys.allocations(),
      ['placement'],
    ],
    meta: { errorToast: false },
  })
}

// ref: 0f56feb0c63e
