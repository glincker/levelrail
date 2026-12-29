// Browse one backup, download a folder or copy a single file back (app_volume_backup_files.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'
import { volumeFileKeys, type VolumeFileListing } from './volumeFiles'

const base = (app: string, volume: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/volumes/${encodeURIComponent(volume)}`

export const backupFolderUrl = (
  app: string,
  volume: string,
  backupId: string,
  dir: string,
) =>
  `${base(app, volume)}/backups/${encodeURIComponent(backupId)}/files?path=${encodeURIComponent(dir)}&archive=tar.gz`

export function useBackupFiles(
  app: string,
  volume: string,
  backupId: string,
  dir: string,
) {
  return useQuery({
    queryKey: ['backup-files', app, volume, backupId, dir] as const,
    queryFn: async ({ signal }) => {
      return apiRequest<VolumeFileListing>(
        `${base(app, volume)}/backups/${encodeURIComponent(backupId)}/files?path=${encodeURIComponent(dir)}`,
        { fallbackMessage: 'list backup files failed', signal },
      )
    },
    // A backup never changes and each listing reads the whole archive.
    staleTime: Infinity,
    retry: false,
  })
}

export function useRestoreBackupFile(
  app: string,
  volume: string,
  backupId: string,
) {
  return useApiMutation<void, { path: string; overwrite: boolean }>({
    meta: { errorToast: false },
    fn: async ({ path, overwrite }) => {
      const res = await fetch(`${base(app, volume)}/files/restore`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ backup_id: backupId, path, overwrite }),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `restore file failed: ${res.status}`),
        )
      }
    },
    invalidate: [volumeFileKeys.all(app, volume)],
  })
}
