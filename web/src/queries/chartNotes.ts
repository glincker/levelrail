// GET/POST/DELETE /api/v1/apps/{name}/chart-notes (internal/api/chart_notes.go).

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { apiRequest } from '../lib/apiRequest'
import { chartPalette } from '../lib/chartPalette'
import { pollMs } from '../lib/pollTier'
import type { ChartMarker } from '../lib/metricChart'
import type { ResolvedTimeRange } from '../lib/timeRange'
import { formatDateTime } from '@/lib/formatDate'
import { useApiMutation } from './useApiMutation'

export interface ChartNote {
  id: string
  at: string
  text: string
  author: string
  created_at: string
}

export interface ChartNotes {
  max_chars: number
  notes: ChartNote[]
}

export const chartNoteKeys = {
  list: (appName: string) => ['apps', appName, 'chart-notes'] as const,
}

const path = (appName: string) =>
  `/api/v1/apps/${encodeURIComponent(appName)}/chart-notes`

export function useChartNotes(appName: string) {
  return useQuery({
    queryKey: chartNoteKeys.list(appName),
    queryFn: ({ signal }) =>
      apiRequest<ChartNotes>(path(appName), {
        signal,
        fallbackMessage: 'load chart notes failed',
      }),
    refetchInterval: pollMs('steady'),
  })
}

/** useChartNoteMarkers maps the notes inside the range to chart markers. */
export function useChartNoteMarkers(
  appName: string,
  range: ResolvedTimeRange | null | undefined,
): ChartMarker[] {
  const { t } = useTranslation('observability')
  const { data } = useChartNotes(appName)
  return useMemo(() => {
    if (!range) return []
    const out: ChartMarker[] = []
    for (const n of data?.notes ?? []) {
      const at = Date.parse(n.at)
      if (at < range.from.getTime() || at > range.to.getTime()) continue
      out.push({
        key: `note-${n.id}`,
        t: at,
        color: chartPalette.selection,
        tooltip: t('chartNotes.tooltip', {
          text: n.text,
          author: n.author,
          time: formatDateTime(new Date(at)),
        }),
        kind: 'note',
      })
    }
    return out
  }, [data, range, t])
}

export function useCreateChartNote(appName: string) {
  return useApiMutation<ChartNote, { text: string; at?: string }>({
    meta: { errorToast: false },
    invalidate: [chartNoteKeys.list(appName)],
    fn: (body) =>
      apiRequest<ChartNote>(path(appName), {
        method: 'POST',
        body,
        fallbackMessage: 'add chart note failed',
      }),
  })
}

export function useDeleteChartNote(appName: string) {
  return useApiMutation<null, string>({
    meta: { errorToast: false },
    invalidate: [chartNoteKeys.list(appName)],
    fn: (id) =>
      apiRequest<null>(`${path(appName)}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete chart note failed',
      }),
  })
}

// ref: cbe92b0c6af1
