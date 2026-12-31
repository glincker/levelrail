import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CopyGlassIcon,
  DownloadGlassIcon,
  ShieldCheckGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Progress } from '@/components/ui/progress'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import {
  backupDownloadURL,
  useBackupHistory,
  useTriggerBackup,
} from '../../queries/backupHistory'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import { useTriggerCloneRestore } from '../../queries/cloneRestore'
import {
  uploadDatabaseImport,
  useImportCheck,
} from '../../queries/databasesData'
import type { BackupHistoryRecord } from '../../types/backupHistory'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { formatDateTime } from '@/lib/formatDate'
import { formatBytes } from '@/lib/format'

const HostedImportDialog = lazy(() =>
  import('./HostedImportDialog').then((m) => ({
    default: m.HostedImportDialog,
  })),
)

export function DatabaseDataActionsCard({
  database,
  engine,
}: {
  database: string
  engine?: string
}) {
  const { t } = useTranslation('databases')
  const { can } = useAbilities()
  const history = useBackupHistory(database)
  const latest = (history.data ?? []).find((b) => b.status === 'succeeded')

  const canDownload = can('read:sensitive')
  const canClone = can('write:sensitive')
  const canImport = can('root')
  const targets = useBackupTargetsOptional()
  const [picked, setPicked] = useState('')
  const targetId = targets.data?.some((x) => x.id === picked)
    ? picked
    : targets.data?.[0]?.id
  const running = history.data?.[0]?.status === 'running'

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('dataActions.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <p className="text-sm text-muted-foreground">
          {t('dataActions.description')}
        </p>
        <BackupNowForm
          database={database}
          running={running}
          allowed={canClone}
          targetId={targetId}
          onPick={setPicked}
        />
        <section aria-label={t('dataActions.download.title')}>
          <div className="flex flex-wrap items-center gap-2">
            {canDownload && latest ? (
              <Button
                size="sm"
                variant="outline"
                nativeButton={false}
                render={
                  <a href={backupDownloadURL(database, latest.id)} download />
                }
              >
                <DownloadGlassIcon className="size-4" aria-hidden="true" />
                {t('dataActions.download.action')}
              </Button>
            ) : (
              <Button size="sm" variant="outline" disabled>
                <DownloadGlassIcon className="size-4" aria-hidden="true" />
                {t('dataActions.download.action')}
              </Button>
            )}
            <span className="text-xs text-muted-foreground">
              {!canDownload
                ? t('dataActions.needsReadSensitive')
                : latest
                  ? t('dataActions.download.source', {
                      when: formatDateTime(new Date(latest.started_at)),
                    })
                  : t('dataActions.download.none')}
            </span>
          </div>
          {canDownload && canClone ? (
            <FreshDownload
              database={database}
              targetId={targetId}
              running={running}
              records={history.data}
            />
          ) : null}
        </section>
        <CloneForm
          database={database}
          backupId={latest?.id}
          allowed={canClone}
        />
        <ImportForm database={database} allowed={canImport} />
        {canImport && engine === 'postgres' ? (
          <HostedImportEntry database={database} />
        ) : null}
      </CardContent>
    </Card>
  )
}

function HostedImportEntry({ database }: { database: string }) {
  const { t } = useTranslation('hostedImport')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        <UploadGlassIcon className="size-4" aria-hidden="true" />
        {t('open')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <HostedImportDialog
            database={database}
            onClose={() => setOpen(false)}
          />
        </Suspense>
      ) : null}
    </>
  )
}

function BackupNowForm({
  database,
  running,
  allowed,
  targetId,
  onPick,
}: {
  database: string
  running: boolean
  allowed: boolean
  targetId: string | undefined
  onPick: (id: string) => void
}) {
  const { t } = useTranslation('databases')
  const targets = useBackupTargetsOptional()
  const list = targets.data ?? []
  const trigger = useTriggerBackup(database)
  const ready = allowed && !!targetId && !running && !trigger.isPending

  function submit(e: React.FormEvent) {
    e.preventDefault()
    if (!ready || !targetId) return
    trigger.mutate(targetId, {
      onSuccess: () =>
        toast.add({ title: t('dataActions.backup.started'), type: 'success' }),
      onError: (error) =>
        toast.add({
          title: t('dataActions.backup.failed'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  return (
    <form
      onSubmit={submit}
      className="flex flex-wrap items-end gap-2"
      aria-label={t('dataActions.backup.title')}
    >
      <div className="min-w-48 flex-1 space-y-1">
        <Label htmlFor={`backup-target-${database}`}>
          {t('dataActions.backup.target')}
        </Label>
        <NativeSelect
          id={`backup-target-${database}`}
          value={targetId ?? ''}
          disabled={!allowed || list.length === 0}
          onChange={(e) => onPick(e.target.value)}
        >
          {list.map((x) => (
            <option key={x.id} value={x.id}>
              {x.name}
            </option>
          ))}
        </NativeSelect>
      </div>
      <Button type="submit" size="sm" disabled={!ready}>
        <ShieldCheckGlassIcon className="size-4" aria-hidden="true" />
        {running || trigger.isPending
          ? t('dataActions.backup.running')
          : t('dataActions.backup.action')}
      </Button>
      <p className="w-full text-xs text-muted-foreground">
        {!allowed
          ? t('dataActions.needsBackupWrite')
          : targets.data
            ? list.length === 0
              ? t('dataActions.backup.noTarget')
              : t('dataActions.backup.hint')
            : targets.isError
              ? t('dataActions.backup.targetsError', {
                  message: targets.error.message,
                })
              : t('dataActions.backup.loadingTargets')}
      </p>
    </form>
  )
}

// Backs up, waits for that run to finish (history polls while running), then downloads it.
function FreshDownload({
  database,
  targetId,
  running,
  records,
}: {
  database: string
  targetId: string | undefined
  running: boolean
  records: BackupHistoryRecord[] | undefined
}) {
  const { t } = useTranslation('databases')
  const trigger = useTriggerBackup(database)
  const started = trigger.data
  const record = records?.find((b) => b.id === started?.id) ?? started
  const waiting = trigger.isPending || record?.status === 'running'
  const readyId = record?.status === 'succeeded' ? record.id : undefined
  const downloaded = useRef<string | null>(null)

  useEffect(() => {
    if (!readyId || downloaded.current === readyId) return
    downloaded.current = readyId
    const link = document.createElement('a')
    link.href = backupDownloadURL(database, readyId)
    link.download = ''
    link.click()
  }, [database, readyId])

  const failure =
    trigger.error?.message ??
    (record && record.status !== 'running' && record.status !== 'succeeded'
      ? (record.error ?? t('dataActions.download.freshFailed'))
      : null)

  return (
    <div className="mt-2 space-y-2">
      <Button
        size="sm"
        variant="outline"
        disabled={!targetId || running || waiting}
        onClick={() => {
          if (targetId) trigger.mutate(targetId)
        }}
      >
        <DownloadGlassIcon className="size-4" aria-hidden="true" />
        {waiting
          ? t('dataActions.download.freshRunning')
          : t('dataActions.download.fresh')}
      </Button>
      {failure ? (
        <Alert variant="destructive">
          <AlertDescription>{failure}</AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}

function CloneForm({
  database,
  backupId,
  allowed,
}: {
  database: string
  backupId: string | undefined
  allowed: boolean
}) {
  const { t } = useTranslation('databases')
  const [name, setName] = useState(`${database}-clone`)
  const clone = useTriggerCloneRestore(database)
  const ready = allowed && !!backupId && name.trim() !== ''

  function submit(e: React.FormEvent) {
    e.preventDefault()
    if (!ready || !backupId) return
    clone.mutate(
      { backup_id: backupId, new_name: name.trim() },
      {
        onSuccess: () =>
          toast.add({
            title: t('dataActions.clone.started', { name: name.trim() }),
            type: 'success',
          }),
        onError: (error) =>
          toast.add({
            title: t('dataActions.clone.failed'),
            description: error.message,
            type: 'error',
          }),
      },
    )
  }

  return (
    <form
      onSubmit={submit}
      className="flex flex-wrap items-end gap-2"
      aria-label={t('dataActions.clone.title')}
    >
      <div className="min-w-48 flex-1 space-y-1">
        <Label htmlFor={`clone-name-${database}`}>
          {t('dataActions.clone.label')}
        </Label>
        <Input
          id={`clone-name-${database}`}
          value={name}
          disabled={!allowed}
          onChange={(e) => setName(e.target.value)}
        />
      </div>
      <Button type="submit" size="sm" disabled={!ready || clone.isPending}>
        <CopyGlassIcon className="size-4" aria-hidden="true" />
        {clone.isPending
          ? t('dataActions.clone.cloning')
          : t('dataActions.clone.action')}
      </Button>
      <p className="w-full text-xs text-muted-foreground">
        {!allowed
          ? t('dataActions.needsWriteSensitive')
          : backupId
            ? t('dataActions.clone.hint')
            : t('dataActions.clone.none')}
      </p>
    </form>
  )
}

function ImportForm({
  database,
  allowed,
}: {
  database: string
  allowed: boolean
}) {
  const { t } = useTranslation('databases')
  const fileRef = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const [confirm, setConfirm] = useState('')
  const [progress, setProgress] = useState<number | null>(null)
  const [error, setError] = useState<string | null>(null)
  const check = useImportCheck(database, allowed && file !== null)
  // The card loads lazily, after the router has already tried the hash.
  const formRef = useRef<HTMLFormElement>(null)
  useEffect(() => {
    if (window.location.hash === '#database-import')
      formRef.current?.scrollIntoView?.()
  }, [])

  const nonEmpty = check.data ? !check.data.empty : false
  const confirmed = !nonEmpty || confirm === database
  const uploading = progress !== null
  const maxBytes = check.data?.max_bytes
  const tooLarge = !!file && !!maxBytes && file.size > maxBytes
  const ready =
    allowed && !!file && !!check.data && !tooLarge && confirmed && !uploading

  async function runImport(e: React.FormEvent) {
    e.preventDefault()
    if (!ready || !file) return
    setError(null)
    setProgress(0)
    const { promise } = uploadDatabaseImport(
      database,
      file,
      { force: nonEmpty, confirm },
      setProgress,
    )
    try {
      await promise
      toast.add({ title: t('dataActions.import.done'), type: 'success' })
      setFile(null)
      setConfirm('')
      if (fileRef.current) fileRef.current.value = ''
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t('dataActions.import.failed'),
      )
    } finally {
      setProgress(null)
    }
  }

  return (
    <form
      id="database-import"
      ref={formRef}
      onSubmit={(e) => void runImport(e)}
      className="space-y-2"
      aria-label={t('dataActions.import.title')}
    >
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-48 flex-1 space-y-1">
          <Label htmlFor={`import-file-${database}`}>
            {t('dataActions.import.label')}
          </Label>
          <Input
            id={`import-file-${database}`}
            ref={fileRef}
            type="file"
            disabled={!allowed || uploading}
            onChange={(e) => {
              setFile(e.target.files?.[0] ?? null)
              setConfirm('')
              setError(null)
            }}
          />
        </div>
        {nonEmpty ? (
          <div className="min-w-40 space-y-1">
            <Label htmlFor={`import-confirm-${database}`}>
              {t('dataActions.import.confirmLabel', { name: database })}
            </Label>
            <Input
              id={`import-confirm-${database}`}
              value={confirm}
              disabled={uploading}
              autoComplete="off"
              onChange={(e) => setConfirm(e.target.value)}
            />
          </div>
        ) : null}
        <Button
          type="submit"
          size="sm"
          variant={nonEmpty ? 'destructive' : 'default'}
          disabled={!ready}
        >
          <UploadGlassIcon className="size-4" aria-hidden="true" />
          {uploading
            ? t('dataActions.import.uploading')
            : nonEmpty
              ? t('dataActions.import.replace')
              : t('dataActions.import.action')}
        </Button>
      </div>
      {!allowed ? (
        <p className="text-xs text-muted-foreground">
          {t('dataActions.needsRoot')}
        </p>
      ) : null}
      {maxBytes && !tooLarge ? (
        <p className="text-xs text-muted-foreground">
          {t('dataActions.import.limit', { size: formatBytes(maxBytes) })}
        </p>
      ) : null}
      {tooLarge ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('dataActions.import.tooLarge', { size: formatBytes(maxBytes) })}
          </AlertDescription>
        </Alert>
      ) : null}
      {nonEmpty ? (
        <Alert variant="warning">
          <AlertDescription>
            {t('dataActions.import.nonEmpty')}
          </AlertDescription>
        </Alert>
      ) : null}
      {check.isError ? <ApiErrorAlert error={check.error} /> : null}
      {uploading ? (
        <Progress
          value={Math.round(progress * 100)}
          aria-label={t('dataActions.import.progress')}
        />
      ) : null}
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
    </form>
  )
}
