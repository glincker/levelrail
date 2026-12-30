import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { envNumber } from '../lib/shellLive'
import type {
  Drill,
  DrillPlan,
  DrillSchedule,
  DrillSummary,
} from '../types/projectDrill'
import { useApiMutation } from './useApiMutation'

const DEFAULT_POLL_MS = 3000
const HISTORY = 10

export const drillKeys = {
  all: (project: string) => ['projects', project, 'drills'] as const,
  list: (project: string) => [...drillKeys.all(project), 'list'] as const,
  plan: (project: string) => [...drillKeys.all(project), 'plan'] as const,
  one: (project: string, id: string) =>
    [...drillKeys.all(project), 'one', id] as const,
  schedule: (project: string) =>
    ['projects', project, 'drill-schedule'] as const,
}

const base = (project: string) =>
  `/api/v1/projects/${encodeURIComponent(project)}`

// Poll only while something runs; a hidden tab stops it.
const pollWhile = (running: boolean) =>
  running
    ? envNumber(import.meta.env.VITE_DRILL_POLL_MS, DEFAULT_POLL_MS)
    : false

export function useDrills(project: string) {
  return useQuery({
    queryKey: drillKeys.list(project),
    queryFn: async ({ signal }) => {
      const body = await apiRequest<{ items: DrillSummary[] }>(
        `${base(project)}/drills?limit=${HISTORY}`,
        { signal, fallbackMessage: 'load drills failed' },
      )
      if (!Array.isArray(body?.items))
        throw new Error('drills returned an unknown answer')
      return body.items
    },
    retry: false,
    refetchInterval: (q) => pollWhile(q.state.data?.[0]?.status === 'running'),
    refetchIntervalInBackground: false,
  })
}

export function useDrill(project: string, id: string, running: boolean) {
  return useQuery({
    queryKey: [...drillKeys.one(project, id), running],
    queryFn: async ({ signal }) => {
      const body = await apiRequest<Drill>(
        `${base(project)}/drills/${encodeURIComponent(id)}`,
        { signal, fallbackMessage: 'load drill failed' },
      )
      if (!Array.isArray(body?.items))
        throw new Error('drill returned an unknown answer')
      return body
    },
    enabled: id !== '',
    retry: false,
    refetchInterval: pollWhile(running),
    refetchIntervalInBackground: false,
  })
}

export function useDrillPlan(project: string) {
  return useQuery({
    queryKey: drillKeys.plan(project),
    queryFn: async ({ signal }) => {
      const body = await apiRequest<DrillPlan>(`${base(project)}/drills/plan`, {
        signal,
        fallbackMessage: 'load drill plan failed',
      })
      if (!Array.isArray(body?.items))
        throw new Error('drill plan returned an unknown answer')
      return body
    },
    retry: false,
  })
}

export function useStartDrill(project: string) {
  return useApiMutation({
    fn: () =>
      apiRequest<{ id: string }>(`${base(project)}/drills`, {
        method: 'POST',
        fallbackMessage: 'start drill failed',
      }),
    invalidate: [drillKeys.all(project)],
    meta: { errorToast: false },
  })
}

export function useCancelDrill(project: string) {
  return useApiMutation({
    fn: async (id: string) => {
      const res = await fetch(
        `${base(project)}/drills/${encodeURIComponent(id)}/cancel`,
        { method: 'POST' },
      )
      if (!res.ok)
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `cancel drill failed: ${res.status}`),
        )
    },
    invalidate: [drillKeys.all(project)],
  })
}

export function useDrillSchedule(project: string) {
  return useQuery({
    queryKey: drillKeys.schedule(project),
    queryFn: ({ signal }) =>
      apiRequest<DrillSchedule>(`${base(project)}/drill-schedule`, {
        signal,
        fallbackMessage: 'load drill schedule failed',
      }),
    retry: false,
  })
}

export function useSetDrillSchedule(project: string) {
  return useApiMutation({
    fn: (every: string) =>
      apiRequest<DrillSchedule>(`${base(project)}/drill-schedule`, {
        method: 'PUT',
        body: { every },
        fallbackMessage: 'save drill schedule failed',
      }),
    invalidate: [drillKeys.schedule(project)],
  })
}

// ref: 5cdf1ae57065
