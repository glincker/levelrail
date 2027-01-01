import { formatDateTime } from '@/lib/formatDate'
import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { formatBytes } from '../../lib/format'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import {
  externalBackupUrl,
  useBackupExternalVolume,
  useExternalAppVolumes,
  type ExternalAppVolume,
} from '../../queries/externalApps'
import { BackupErrorHint } from '../backups/BackupErrorHint'
import { CancelRunButton } from '../backups/CancelRunButton'

const VARIANT = {
  running: 'muted',
  succeeded: 'success',
  failed: 'warning',
  canceled: 'outline',
} as const

function Volume({
  app,
  volume,
  targetId,
}: Readonly<{ app: string; volume: ExternalAppVolume; targetId: string }>) {
  const { t } = useTranslation('externalApps')
  const { t: tb } = useTranslation('backups')
  const backup = useBackupExternalVolume(app)
  const [last] = volume.backups
  const done = volume.backups.find((b) => b.status === 'succeeded')
  return (
    <li className="flex flex-wrap items-center gap-2 border-t border-border px-4 py-3">
      <div className="min-w-0 flex-1">
        <p className="font-medium break-all">{volume.name}</p>
        <p className="font-mono break-all text-muted-foreground">
          {volume.path}
        </p>
        {last?.status === 'failed' ? (
          <p className="break-all text-destructive">{last.error}</p>
        ) : null}
        {last?.status === 'failed' ? (
          <BackupErrorHint error={last.error} className="block" />
        ) : null}
      </div>
      {last ? (
        <>
          <Badge variant={VARIANT[last.status]}>
            {last.status === 'canceled'
              ? tb('cancelRun.canceled')
              : t(`backup.${last.status}`)}
          </Badge>
          <span className="text-muted-foreground">
            {formatDateTime(last.started_at)}
          </span>
        </>
      ) : (
        <span className="text-muted-foreground">{t('backup.never')}</span>
      )}
      {last?.status === 'running' ? (
        <CancelRunButton kind="backup" id={last.id} />
      ) : null}
      {done ? (
        <a
          className={buttonVariants({ size: 'sm', variant: 'outline' })}
          href={externalBackupUrl(app, volume.name, done.id)}
          download
        >
          <DownloadGlassIcon size="1.4em" />
          {t('download', { size: formatBytes(done.size_bytes) })}
        </a>
      ) : null}
      <Button
        size="sm"
        variant="outline"
        aria-label={t('backUpLabel', { name: volume.name })}
        disabled={
          targetId === '' || backup.isPending || last?.status === 'running'
        }
        onClick={() => {
          backup.mutate({ volume: volume.name, targetId })
        }}
      >
        {t('backUp')}
      </Button>
    </li>
  )
}

// One POST per volume, so one refusal does not stop the rest.
function BackUpAll({
  app,
  volumes,
  targetId,
}: Readonly<{ app: string; volumes: ExternalAppVolume[]; targetId: string }>) {
  const { t } = useTranslation('liftExternal')
  const backup = useBackupExternalVolume(app)
  const [results, setResults] = useState<Partial<Record<string, string>>>({})
  const [busy, setBusy] = useState(false)
  const idle = volumes.filter((v) => v.backups[0]?.status !== 'running')
  async function run() {
    setBusy(true)
    setResults({})
    for (const v of idle) {
      let line: string
      try {
        await backup.mutateAsync({ volume: v.name, targetId })
        line = t('started', { name: v.name })
      } catch (e) {
        const error = e instanceof Error ? e.message : String(e)
        line = t('failed', { name: v.name, error })
      }
      setResults((r) => ({ ...r, [v.name]: line }))
    }
    setBusy(false)
  }
  return (
    <div className="space-y-1 border-t border-border px-4 py-3">
      <Button
        size="sm"
        disabled={targetId === '' || busy || idle.length === 0}
        onClick={() => void run()}
      >
        {t('backUpAll')}
      </Button>
      <ul aria-live="polite" className="break-all text-muted-foreground">
        {Object.entries(results).map(([volume, line]) => (
          <li key={volume}>{line}</li>
        ))}
      </ul>
    </div>
  )
}

/** Copies of the app's named volumes, and what a copy leaves out. */
export function ExternalAppBackups({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('externalApps')
  const { t: tx } = useTranslation('externalBackup')
  const query = useExternalAppVolumes(name)
  const all = query.data ?? []
  const volumes = all.filter((v) => !v.skipped)
  const skipped = all.filter((v) => v.skipped)
  const targets = useBackupTargetsOptional().data
  const [picked, setPicked] = useState('')
  const targetId = picked || (targets?.[0]?.id ?? '')
  if (!query.data) return null
  return (
    <Card className="gap-0 py-0 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-2 p-4">
        <div>
          <h2 className="text-base font-semibold">{t('backups')}</h2>
          <p className="text-muted-foreground">{t('backupNote')}</p>
        </div>
        {volumes.length === 0 ? null : targets?.length === 0 ? (
          <Link to="/settings/backup-targets" className="underline">
            {t('addTarget')}
          </Link>
        ) : (
          <div className="flex items-center gap-2">
            <Label htmlFor="external-backup-target">{t('target')}</Label>
            <NativeSelect
              id="external-backup-target"
              value={targetId}
              onChange={(e) => {
                setPicked(e.target.value)
              }}
            >
              {(targets ?? []).map((target) => (
                <option key={target.id} value={target.id}>
                  {target.name}
                </option>
              ))}
            </NativeSelect>
          </div>
        )}
      </div>
      {volumes.length > 1 && targetId !== '' ? (
        <BackUpAll app={name} volumes={volumes} targetId={targetId} />
      ) : null}
      {volumes.length === 0 ? (
        <p className="border-t border-border px-4 py-3">{tx('nothing')}</p>
      ) : (
        <ul>
          {volumes.map((v) => (
            <Volume key={v.name} app={name} volume={v} targetId={targetId} />
          ))}
        </ul>
      )}
      {skipped.length > 0 ? (
        <div className="border-t border-border px-4 py-3">
          <h3 className="font-medium">{tx('skippedTitle')}</h3>
          <ul className="font-mono break-all text-muted-foreground">
            {skipped.map((v) => (
              <li key={`${v.source}:${v.path}`}>
                {v.source} {'->'} {v.path}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </Card>
  )
}
