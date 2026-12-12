import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { formatDate, formatSize } from '../lib/format'
import {
  useSetVolumeBackupSchedule,
  type VolumeBackupScheduleRecord,
} from '../queries/volumeBackupSchedule'
import { BrandTile } from './BrandLogoBadge'

const BRAND_NAME = 'SQLite'

// VolumeSqliteCopies is the SQLite part of a saved volume schedule: the database
// file, and the short-interval copy switch once a path is saved.
export function VolumeSqliteCopies({
  appName,
  volumeName,
  schedule,
}: {
  appName: string
  volumeName: string
  schedule: VolumeBackupScheduleRecord
}) {
  const { t } = useTranslation('backups')
  const { t: tCommon } = useTranslation('common')
  const { can } = useAbilities()
  const allowed = can('write:sensitive')
  const save = useSetVolumeBackupSchedule(appName, volumeName)
  const savedPath = schedule.sqlite_path ?? ''
  const [path, setPath] = useState(savedPath)
  const intervalSeconds = schedule.continuous_interval_seconds
  const minutes = intervalSeconds ? Math.ceil(intervalSeconds / 60) : undefined

  function put(sqlitePath: string, continuous?: boolean) {
    save.mutate(
      {
        target_id: schedule.target_id ?? '',
        schedule: schedule.schedule ?? '',
        retain: schedule.retain,
        retain_days: schedule.retain_days,
        sqlite_path: sqlitePath,
        continuous,
      },
      {
        onSuccess: () => {
          toast.add({ title: t('sqliteCopies.saved'), type: 'success' })
        },
      },
    )
  }

  return (
    <section
      aria-label={t('sqliteCopies.title')}
      className="space-y-3 border-t border-border pt-3"
    >
      <div className="flex items-center gap-2">
        <BrandTile name="sqlite" label={BRAND_NAME} size="xs" />
        <h4 className="text-sm font-medium text-foreground">
          {t('sqliteCopies.title')}
        </h4>
      </div>

      <form
        className="space-y-1"
        onSubmit={(e) => {
          e.preventDefault()
          put(path.trim())
        }}
      >
        <Label htmlFor="volume-sqlite-path">
          {t('sqliteCopies.pathLabel')}
        </Label>
        <div className="flex flex-wrap items-center gap-2">
          <Input
            id="volume-sqlite-path"
            className="w-full min-w-0 sm:w-72"
            placeholder="data/app.db"
            value={path}
            aria-describedby="volume-sqlite-path-hint"
            onChange={(e) => {
              setPath(e.target.value)
            }}
          />
          <Button
            type="submit"
            size="sm"
            variant="outline"
            disabled={!allowed || save.isPending || path.trim() === savedPath}
          >
            {t('sqliteCopies.savePath')}
          </Button>
        </div>
        <p
          id="volume-sqlite-path-hint"
          className="text-xs text-muted-foreground"
        >
          {t('sqliteCopies.pathHint')}
        </p>
      </form>

      {savedPath ? (
        <div className="flex items-start gap-3">
          <Switch
            id="volume-sqlite-continuous"
            checked={schedule.continuous ?? false}
            disabled={!allowed || save.isPending}
            aria-describedby="volume-sqlite-continuous-hint"
            onCheckedChange={(on: boolean) => {
              put(savedPath, on)
            }}
          />
          <div className="min-w-0 space-y-0.5">
            <Label htmlFor="volume-sqlite-continuous">
              {t('sqliteCopies.toggle')}
            </Label>
            <p
              id="volume-sqlite-continuous-hint"
              className="text-xs text-muted-foreground"
            >
              {schedule.continuous && minutes
                ? t('sqliteCopies.lossWindow', { count: minutes })
                : t('sqliteCopies.toggleHint')}
            </p>
          </div>
        </div>
      ) : null}

      {!allowed ? (
        <p className="text-xs text-muted-foreground">
          {tCommon('roleGate.needsAdmin')}
        </p>
      ) : null}

      {savedPath && schedule.continuous ? (
        <dl className="grid grid-cols-2 gap-3 text-sm">
          <div>
            <dt className="text-xs text-muted-foreground uppercase">
              {t('sqliteCopies.lastCopy')}
            </dt>
            <dd className="mt-1 text-foreground">
              {formatDate(
                schedule.continuous_last_copy_at,
                t('sqliteCopies.noCopy'),
              )}
            </dd>
          </div>
          {schedule.continuous_last_copy_at ? (
            <div>
              <dt className="text-xs text-muted-foreground uppercase">
                {t('sqliteCopies.size')}
              </dt>
              <dd className="mt-1 text-foreground">
                {formatSize(schedule.continuous_last_bytes ?? 0)}
              </dd>
            </div>
          ) : null}
        </dl>
      ) : null}

      {schedule.continuous && schedule.continuous_last_error ? (
        <Alert variant="destructive">
          <AlertDescription className="break-words">
            {t('sqliteCopies.lastError', {
              error: schedule.continuous_last_error,
            })}
          </AlertDescription>
        </Alert>
      ) : null}
      {save.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{save.error.message}</AlertDescription>
        </Alert>
      ) : null}
    </section>
  )
}

// ref: 57aff25a9441
