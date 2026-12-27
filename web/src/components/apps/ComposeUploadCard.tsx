import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { appKeys } from '../../queries/apps'
import {
  ComposeUploadInterrupted,
  uploadCompose,
} from '../../queries/composeUpload'

// The newest lines only, so a long build does not grow the page without end.
const LOG_LINES = 500

type Result = { ok: true } | { ok: false; message: string }

export default function ComposeUploadCard({
  appName,
}: Readonly<{ appName: string }>) {
  const { t } = useTranslation('compose')
  const client = useQueryClient()
  const canDeploy = useCanDeploy()
  const fileId = useId()
  const pathId = useId()
  const [file, setFile] = useState<File>()
  const [composePath, setComposePath] = useState('')
  const [confirming, setConfirming] = useState(false)
  const [running, setRunning] = useState(false)
  const [log, setLog] = useState<string[]>([])
  const [result, setResult] = useState<Result>()

  if (!canDeploy) return null

  async function deploy(archive: File) {
    setConfirming(false)
    setRunning(true)
    setLog([])
    setResult(undefined)
    try {
      await uploadCompose({
        appName,
        file: archive,
        composePath: composePath.trim(),
        onLog: (line) => setLog((prev) => [...prev.slice(1 - LOG_LINES), line]),
      })
      setResult({ ok: true })
    } catch (err) {
      setResult({
        ok: false,
        message:
          err instanceof ComposeUploadInterrupted || !(err instanceof Error)
            ? t('upload.interrupted')
            : err.message,
      })
    } finally {
      setRunning(false)
      void client.invalidateQueries({ queryKey: appKeys.all })
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('upload.title')}</CardTitle>
        <p className="text-sm text-muted-foreground">{t('upload.intro')}</p>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-end">
          <div className="flex-1 space-y-1.5">
            <Label htmlFor={fileId}>{t('upload.archive')}</Label>
            <Input
              id={fileId}
              type="file"
              accept=".zip,.tar.gz,.tgz"
              disabled={running}
              onChange={(e) => {
                setFile(e.target.files?.[0])
                setResult(undefined)
              }}
            />
          </div>
          <div className="flex-1 space-y-1.5">
            <Label htmlFor={pathId}>{t('upload.composePath')}</Label>
            <Input
              id={pathId}
              value={composePath}
              disabled={running}
              autoComplete="off"
              onChange={(e) => setComposePath(e.target.value)}
            />
          </div>
          <Button
            type="button"
            disabled={!file || running}
            onClick={() => setConfirming(true)}
          >
            {running ? t('upload.deploying') : t('upload.deploy')}
          </Button>
        </div>
        {log.length > 0 ? (
          <pre
            aria-label={t('upload.log')}
            className="max-h-64 overflow-auto rounded-md bg-muted p-3 text-xs whitespace-pre-wrap"
          >
            {log.join('\n')}
          </pre>
        ) : null}
        {result ? (
          <p
            role={result.ok ? 'status' : 'alert'}
            className={`text-sm ${result.ok ? 'text-foreground' : 'text-destructive'}`}
          >
            {result.ok
              ? t('upload.done')
              : t('upload.failed', { message: result.message })}
          </p>
        ) : null}
        {confirming && file ? (
          <ConfirmDialog
            open
            onOpenChange={setConfirming}
            title={t('upload.confirmTitle', {
              name: appName,
              file: file.name,
            })}
            description={t('upload.confirmBody')}
            confirmLabel={t('upload.deploy')}
            onConfirm={() => void deploy(file)}
          />
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 517d0d7bce46
