import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Matches internal/fixit's Explanation.
export interface DoctorExplanation {
  id: string
  plain: string
  why: string
  next: string
  fix_id?: string
  kind: string
}

export const doctorExplainKeys = {
  one: (id: string) => ['doctor-explain', id] as const,
}

export function doctorExplainQueryOptions(id: string) {
  return queryOptions({
    queryKey: doctorExplainKeys.one(id),
    queryFn: async ({ signal }): Promise<DoctorExplanation> => {
      return apiRequest<DoctorExplanation>(
        `/api/v1/doctor/explain?id=${encodeURIComponent(id)}`,
        { fallbackMessage: 'explain check failed', signal },
      )
    },
    // The server text is a fixed table, so it never goes stale in a session.
    staleTime: Infinity,
  })
}

/** Lazy: nothing is fetched until `enabled` flips true (first open). */
export function useDoctorExplanation(id: string, enabled: boolean) {
  return useQuery({ ...doctorExplainQueryOptions(id), enabled })
}
