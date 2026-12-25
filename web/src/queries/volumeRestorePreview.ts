// File level comparisons of a live volume (app_volume_restore_preview.go): what a
// restore would change, and what a set of backup exclude paths covers.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface FileTotals {
  files: number
  bytes: number
}

export type RestoreChangeKind = 'delete' | 'overwrite' | 'add'

export interface VolumeRestorePreview {
  backup_id: string
  taken_at: string
  excluded_paths: string[] | null
  add: FileTotals
  overwrite: FileTotals
  delete: FileTotals
  unchanged: FileTotals
  left_out: FileTotals
  changes:
    | {
        path: string
        change: RestoreChangeKind
        size_bytes: number
        left_out?: boolean
      }[]
    | null
  truncated: boolean
  incomplete: boolean
}

export interface ExcludeCheck {
  total: FileTotals
  excluded: FileTotals
  rules: ({ path: string } & FileTotals)[] | null
}

const base = (app: string, volume: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/volumes/${encodeURIComponent(volume)}`

async function getJson<T>(url: string, signal: AbortSignal): Promise<T> {
  const res = await fetch(url, { signal })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `compare files failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

// Both walk the whole volume, so leaving the dialog cancels them and nothing refetches on focus.
const once = {
  retry: false,
  gcTime: 0,
  refetchOnWindowFocus: false,
  refetchOnReconnect: false,
} as const

export function useVolumeRestorePreview(
  app: string,
  volume: string,
  backupId: string,
) {
  return useQuery({
    ...once,
    queryKey: ['volume-restore-preview', app, volume, backupId] as const,
    queryFn: ({ signal }) =>
      getJson<VolumeRestorePreview>(
        `${base(app, volume)}/backups/${encodeURIComponent(backupId)}/restore-preview`,
        signal,
      ),
  })
}

/** Runs once `paths` is set; null means nothing was asked yet. */
export function useVolumeExcludeCheck(
  app: string,
  volume: string,
  paths: string[] | null,
) {
  return useQuery({
    ...once,
    queryKey: ['volume-exclude-check', app, volume, paths] as const,
    enabled: paths !== null,
    queryFn: ({ signal }) => {
      const query = new URLSearchParams((paths ?? []).map((p) => ['path', p]))
      return getJson<ExcludeCheck>(
        `${base(app, volume)}/backup-policy/exclude-check?${query.toString()}`,
        signal,
      )
    },
  })
}

// ref: 7c27f37ce504
