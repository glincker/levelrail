import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import { useHubStepUp } from '../../hooks/useHubStepUp'
import {
  useCaptureHostConfig,
  useHostConfigFiles,
  useHostConfigPreview,
  useHostConfigSnapshots,
  useRestoreHostConfigFile,
  type HostConfigFile,
} from '../../queries/hostConfig'

function RestoreDialog({
  snapshot,
  file,
  onClose,
}: Readonly<{ snapshot: string; file: HostConfigFile; onClose: () => void }>) {
  const { t } = useTranslation('hostConfig')
  const preview = useHostConfigPreview(snapshot, file.path)
  const restore = useRestoreHostConfigFile()
  const [confirm, setConfirm] = useState('')
  const stepUp = useHubStepUp('host', (e) => {
    toast.add({
      title: e instanceof Error ? e.message : String(e),
      type: 'error',
    })
  })
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={file.path}
      subtitle={file.redacted ? t('redacted') : t('restoreHint')}
    >
      <div className="space-y-3">
        {preview.error && (
          <p role="alert" className="text-sm text-destructive">
            {preview.error.message}
          </p>
        )}
        {preview.data && (
          <pre className="max-h-72 overflow-auto rounded bg-muted p-2 font-mono text-xs">
            {preview.data.lines.length === 0
              ? t('same')
              : preview.data.lines.map((l) => `${l.op} ${l.text}`).join('\n')}
          </pre>
        )}
        {!file.redacted && (
          <Input
            aria-label={t('confirm')}
            placeholder={t('confirm')}
            autoComplete="off"
            value={confirm}
            onChange={(e) => {
              setConfirm(e.target.value)
            }}
          />
        )}
      </div>
      <ModalFooter>
        {(preview.data?.safe_lines?.length ?? 0) > 0 && (
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              void navigator.clipboard
                .writeText(preview.data?.safe_lines?.join('\n') ?? '')
                .then(() => {
                  toast.add({ title: t('copied'), type: 'success' })
                })
            }}
          >
            {t('copySafe')}
          </Button>
        )}
        <Button
          type="button"
          variant="destructive"
          disabled={file.redacted || confirm !== file.path || restore.isPending}
          onClick={() => {
            void stepUp.run(async () => {
              await restore.mutateAsync({ id: snapshot, path: file.path })
              toast.add({ title: t('restored'), type: 'success' })
              onClose()
            })
          }}
        >
          {t('restore')}
        </Button>
      </ModalFooter>
      {stepUp.dialog}
    </ModalShell>
  )
}

export function HostConfig() {
  const { t } = useTranslation('hostConfig')
  const snapshots = useHostConfigSnapshots()
  const capture = useCaptureHostConfig()
  const [open, setOpen] = useState('')
  const [file, setFile] = useState<HostConfigFile | null>(null)
  const files = useHostConfigFiles(open)
  // 501 and 403 hide the card instead of showing controls that cannot work.
  if (!snapshots.data) return null
  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-2">
        <CardTitle>{t('title')}</CardTitle>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={capture.isPending}
          onClick={() => {
            capture.mutate(undefined, {
              onSuccess: (out) =>
                toast.add({
                  title: t(out.changed ? 'captured' : 'unchanged'),
                  type: 'success',
                }),
              onError: (e) => {
                toast.add({ title: e.message, type: 'error' })
              },
            })
          }}
        >
          {t('capture')}
        </Button>
      </CardHeader>
      <CardContent className="space-y-2 text-sm">
        {snapshots.data.length === 0 && (
          <p className="text-muted-foreground">{t('empty')}</p>
        )}
        <ul className="space-y-1">
          {snapshots.data.map((s) => (
            <li key={s.id}>
              <button
                type="button"
                className="underline"
                aria-expanded={open === s.id}
                onClick={() => {
                  setOpen(open === s.id ? '' : s.id)
                }}
              >
                {formatDateTime(s.created_at)}
              </button>{' '}
              <span className="text-muted-foreground">
                {t('files', { number: s.files })}
              </span>
              {open === s.id && (
                <ul className="mt-1 ml-4 space-y-1">
                  {(files.data ?? []).map((f) => (
                    <li key={f.path}>
                      <button
                        type="button"
                        className="font-mono underline"
                        onClick={() => {
                          setFile(f)
                        }}
                      >
                        {f.path}
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </li>
          ))}
        </ul>
      </CardContent>
      {file && (
        <RestoreDialog
          snapshot={open}
          file={file}
          onClose={() => {
            setFile(null)
          }}
        />
      )}
    </Card>
  )
}

// ref: 8eac236fbd06
