// Fetchers and hooks for recorded terminal sessions
// (internal/api/terminal_recordings.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'
import { useInvalidatingMutation } from '../lib/useInvalidatingMutation'

export interface TerminalRecording {
  id: string
  app: string
  actor: string
  command?: string
  started_at: string
  ended_at?: string
  exit_code: number
  bytes: number
  masked_count: number
  state: 'recording' | 'complete' | 'truncated' | 'interrupted'
}

export interface TerminalRecordingList {
  enabled: boolean
  recordings: TerminalRecording[]
}

interface ReplayPage {
  chunks: { seq: number; offset_ms: number; data: string }[]
  next_after?: number
  damaged: boolean
}

export interface TerminalReplayText {
  text: string
  damaged: boolean
}

const appUrl = (name: string) =>
  `/api/v1/apps/${encodeURIComponent(name)}/terminal-recordings`

const keys = {
  list: (name: string) => ['terminalRecordings', name] as const,
  replay: (name: string, id: string) =>
    ['terminalRecordings', name, id] as const,
}

async function getJson<T>(url: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(url, { signal: readSignal(signal) })
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, 'recording'))
  }
  return (await res.json()) as T
}

async function fetchReplay(
  name: string,
  id: string,
  signal?: AbortSignal,
): Promise<TerminalReplayText> {
  const base = `${appUrl(name)}/${encodeURIComponent(id)}`
  const parts: string[] = []
  let damaged = false
  let after: number | undefined = -1
  while (after !== undefined) {
    const page: ReplayPage = await getJson<ReplayPage>(
      `${base}?after=${after}`,
      signal,
    )
    for (const chunk of page.chunks) parts.push(chunk.data)
    damaged = damaged || page.damaged
    after = page.next_after
  }
  return { text: parts.join(''), damaged }
}

export function useTerminalRecordings(name: string) {
  return useQuery({
    queryKey: keys.list(name),
    queryFn: ({ signal }) =>
      getJson<TerminalRecordingList>(appUrl(name), signal),
    retry: false,
  })
}

export function useTerminalReplay(name: string, id: string) {
  return useQuery({
    queryKey: keys.replay(name, id),
    queryFn: ({ signal }) => fetchReplay(name, id, signal),
    retry: false,
    gcTime: 0,
  })
}

export function useDeleteTerminalRecording(name: string) {
  return useInvalidatingMutation<void, string>({
    mutationFn: async (id) => {
      const res = await fetch(
        `/api/v1/terminal-recordings/${encodeURIComponent(id)}`,
        { method: 'DELETE' },
      )
      if (!res.ok) {
        throw new ApiError(res.status, await readErrorMessage(res, 'recording'))
      }
    },
    invalidate: () => [keys.list(name)],
  })
}
