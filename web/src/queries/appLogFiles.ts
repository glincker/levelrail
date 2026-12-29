import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// GET /api/v1/apps/{name}/log-files (internal/api/app_log_files.go).
export interface AppLogFileList {
  files: { path: string; size: number; modified: string }[]
  truncated?: boolean
  searchable: boolean
}

export interface AppLogFileTail {
  path: string
  size: number
  lines: string[]
  truncated?: boolean
}

const FOLLOW_MS = 4000

async function getJSON<T>(url: string, signal: AbortSignal): Promise<T> {
  return apiRequest<T>(url, { signal, fallbackMessage: 'log files failed' })
}

const base = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/log-files`

export function useAppLogFiles(app: string) {
  return useQuery({
    queryKey: ['app-log-files', app],
    queryFn: ({ signal }) => getJSON<AppLogFileList>(base(app), signal),
    retry: false,
  })
}

export function useAppLogFileTail(app: string, path: string, follow: boolean) {
  return useQuery({
    queryKey: ['app-log-file-tail', app, path],
    queryFn: ({ signal }) =>
      getJSON<AppLogFileTail>(
        `${base(app)}/tail?path=${encodeURIComponent(path)}`,
        signal,
      ),
    enabled: path !== '',
    refetchInterval: follow ? FOLLOW_MS : false,
    retry: false,
  })
}

// ref: e0c0f29d4440
