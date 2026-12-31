import { LoadError } from '@/components/LoadError'
import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Progress } from '@/components/ui/progress'
import { appDetailQueryOptions, useStartApp, useStopApp } from '../queries/apps'
import { useImportVolume } from '../queries/volumeActions'

/** Uploads a tar.gz into one volume. The server only accepts a stopped app and an empty volume unless overwrite is on. */
export function VolumeImportDialog({
  app,
  volume,
  onClose,
}: {
  app: string
  volume: string
  onClose: () => void
}) {
  const { t } = useTranslation('appFiles')
  const fileId = useId()
  const overwriteId = useId()
  const detail = useQuery(appDetailQueryOptions(app))
  const stop = useStopApp()
  const start = useStartApp()
  const upload = useImportVolume(app, volume)
  const [archive, setArchive] = useState<File | null>(null)
  const [overwrite, setOverwrite] = useState(false)
  const [progress, setProgress] = useState(0)
  const stopped = detail.data?.suspended === true
  const running = detail.data?.suspended === false
  const failure = upload.error ?? stop.error ?? start.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        // Closing would hide the outcome of an upload that keeps running.
        if (!open && !upload.isPending) onClose()
      }}
      keepOpenOnOutsidePress
      size="md"
      title={t('volumes.import.title', { name: volume })}
      subtitle={t('volumes.import.description')}
      focusBody
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (!archive || !stopped) return
          setProgress(0)
          upload.mutate({ archive, overwrite, onProgress: setProgress })
        }}
      >
        {detail.isError && !detail.data ? (
          <LoadError
            error={detail.error}
            onRetry={() => void detail.refetch()}
          />
        ) : null}
        {running ? (
          <Alert variant="warning">
            <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
              {t('volumes.import.stopFirst', { app })}
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={stop.isPending}
                onClick={() => {
                  upload.reset()
                  stop.mutate(app)
                }}
              >
                {stop.isPending
                  ? t('volumes.import.stopping')
                  : t('volumes.import.stop')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}
        <div className="space-y-1.5">
          <Label htmlFor={fileId}>{t('volumes.import.file')}</Label>
          <Input
            id={fileId}
            type="file"
            accept=".tar.gz,.tgz,application/gzip"
            disabled={upload.isPending}
            onChange={(e) => {
              upload.reset()
              setArchive(e.target.files?.[0] ?? null)
            }}
          />
        </div>
        <div className="flex items-start gap-2">
          <Checkbox
            id={overwriteId}
            checked={overwrite}
            disabled={upload.isPending}
            onCheckedChange={(next) => {
              upload.reset()
              setOverwrite(next === true)
            }}
            className="mt-0.5"
          />
          <div className="space-y-1">
            <Label htmlFor={overwriteId}>{t('volumes.import.overwrite')}</Label>
            <p className="text-xs text-muted-foreground">
              {t('volumes.import.overwriteHint')}
            </p>
          </div>
        </div>
        {upload.isPending ? (
          <Progress
            value={Math.round(progress * 100)}
            aria-label={t('volumes.import.progress')}
          />
        ) : null}
        {failure ? (
          <Alert variant="destructive">
            <AlertDescription>
              {failure.message === 'network'
                ? t('volumes.import.network')
                : failure.message}
            </AlertDescription>
          </Alert>
        ) : null}
        {upload.isSuccess ? (
          <Alert variant="success">
            <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
              <span>
                {t('volumes.import.done', { entries: upload.data.entries })}{' '}
                {upload.data.warning}
              </span>
              {stopped ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={start.isPending}
                  onClick={() => {
                    start.mutate(app)
                  }}
                >
                  {t('volumes.import.start')}
                </Button>
              ) : null}
            </AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            disabled={upload.isPending}
            onClick={onClose}
          >
            {t('volumes.import.close')}
          </Button>
          <Button
            type="submit"
            writeAction
            disabled={
              !archive || !stopped || upload.isPending || upload.isSuccess
            }
          >
            {upload.isPending
              ? t('volumes.import.uploading')
              : t('volumes.import.submit')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}
