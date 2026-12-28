import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface SqlReport {
  channel_id: string
  when: string
  format: string
  match_column?: string
  match_op?: string
  match_value?: string
  stale?: boolean
  last_status?: string
}

const path = (database: string, schedule: string) =>
  `/api/v1/databases/${encodeURIComponent(database)}/sql-schedules/${encodeURIComponent(schedule)}/report`

const key = (database: string, schedule: string) =>
  ['sql-report', database, schedule] as const

export function useSqlReport(database: string, schedule: string) {
  return useQuery({
    queryKey: key(database, schedule),
    queryFn: () =>
      apiRequest<SqlReport>(path(database, schedule), {
        method: 'GET',
        fallbackMessage: 'could not load the delivery',
      }),
    retry: false,
  })
}

/** Saves the delivery, or removes it when report is null. */
export function useSaveSqlReport(database: string, schedule: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (report: SqlReport | null) =>
      apiRequest<unknown>(path(database, schedule), {
        method: report ? 'PUT' : 'DELETE',
        body: report ?? undefined,
        fallbackMessage: 'could not save the delivery',
      }),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: key(database, schedule),
      })
    },
  })
}
