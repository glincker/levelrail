import { EmptyState } from '@/components/ui/empty-state'
import { lazy, Suspense, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CopyGlassIcon,
  DownloadGlassIcon,
  FileTextGlassIcon,
  PencilGlassIcon,
  PlusGlassIcon,
  TrashGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { downloadText } from '@/lib/sqlConsole/export'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import {
  useAppFiles,
  useDeleteAppFile,
  usePutAppFile,
  type AppFile,
} from '../queries/appFiles'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useDiscardConfirm } from '@/hooks/useUnsavedGuard'

const CopyFileDialog = lazy(() =>
  import('./appFiles/CopyFileDialog').then((m) => ({
    default: m.CopyFileDialog,
  })),
)

const MODE_PATTERN = /^0?[0-7]{3,4}$/
const DEFAULT_MODE = '0644'

export function AppFilesCard({ appName }: { appName: string }) {
  const { t } = useTranslation('appFiles')
  const query = useAppFiles(appName)
  const [editing, setEditing] = useState<AppFile | 'new' | null>(null)
  const [deleting, setDeleting] = useState<AppFile | null>(null)
  // Tied to its app, so another app's page never inherits an open copy.
  const [copying, setCopying] = useState<{
    appName: string
    file: AppFile
  } | null>(null)
  // Dropped, not just hidden: coming back must not reopen it with old text.
  if (copying && copying.appName !== appName) setCopying(null)

  const files = query.data?.files ?? []

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-3">
        <CardTitle className="flex items-center gap-2">
          <FileTextGlassIcon className="size-5" aria-hidden="true" />
          {t('title')}
        </CardTitle>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => setEditing('new')}
        >
          <PlusGlassIcon size="1.4em" />
          {t('add')}
        </Button>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">{t('description')}</p>
        {query.isLoading ? (
          <Skeleton className="h-10 w-full" />
        ) : query.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {t('loadError')}
          </p>
        ) : files.length === 0 ? (
          <EmptyState
            kind="first-run"
            icon={<FileTextGlassIcon className="size-5" aria-hidden="true" />}
            title={t('empty')}
            description={t('emptyHint')}
          />
        ) : (
          <ul className="divide-y rounded-lg border">
            {files.map((file) => (
              <li
                key={file.path}
                className="flex items-center justify-between gap-3 px-3 py-2"
              >
                <div className="flex min-w-0 items-center gap-2">
                  <TruncatedText
                    as="span"
                    text={file.path}
                    className="truncate font-mono text-sm"
                  />
                  <Badge variant="outline" className="font-mono">
                    {file.mode}
                  </Badge>
                  {file.redacted ? (
                    <Badge variant="muted">{t('redacted')}</Badge>
                  ) : null}
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  {!file.redacted && file.content !== undefined ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      onClick={() =>
                        downloadText(
                          file.path.slice(file.path.lastIndexOf('/') + 1),
                          'text/plain',
                          file.content ?? '',
                        )
                      }
                    >
                      <DownloadGlassIcon size="1.4em" />
                      <span className="sr-only">
                        {t('download', { path: file.path })}
                      </span>
                    </Button>
                  ) : null}
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => setCopying({ appName, file })}
                  >
                    <CopyGlassIcon size="1.4em" />
                    <span className="sr-only">
                      {t('copy.open', { path: file.path })}
                    </span>
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => setEditing(file)}
                  >
                    <PencilGlassIcon size="1.4em" />
                    <span className="sr-only">
                      {t('edit', { path: file.path })}
                    </span>
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => setDeleting(file)}
                  >
                    <TrashGlassIcon size="1.4em" />
                    <span className="sr-only">
                      {t('delete', { path: file.path })}
                    </span>
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
      {editing !== null ? (
        <FileDialog
          appName={appName}
          file={editing === 'new' ? null : editing}
          onClose={() => setEditing(null)}
        />
      ) : null}
      {copying?.appName === appName ? (
        <Suspense fallback={null}>
          <CopyFileDialog
            key={`${appName}:${copying.file.path}`}
            appName={appName}
            file={copying.file}
            onClose={() => setCopying(null)}
          />
        </Suspense>
      ) : null}
      {deleting !== null ? (
        <DeleteDialog
          appName={appName}
          file={deleting}
          onClose={() => setDeleting(null)}
        />
      ) : null}
    </Card>
  )
}

function FileDialog({
  appName,
  file,
  onClose,
}: {
  appName: string
  file: AppFile | null
  onClose: () => void
}) {
  const { t } = useTranslation('appFiles')
  const id = useId()
  const put = usePutAppFile(appName)
  const [path, setPath] = useState(file?.path ?? '')
  const [mode, setMode] = useState(file?.mode ?? DEFAULT_MODE)
  // A redacted file has no content to prefill, so editing starts empty.
  const [content, setContent] = useState(file?.content ?? '')
  const [secret, setSecret] = useState(file?.secret ?? false)
  const [restart, setRestart] = useState(false)
  const [loadError, setLoadError] = useState(false)
  const picker = useRef<HTMLInputElement>(null)

  async function loadFile(source: File | undefined) {
    if (!source) return
    setLoadError(false)
    try {
      const bytes = await source.arrayBuffer()
      const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
      if (text.includes('\u0000')) throw new Error('binary')
      setContent(text)
    } catch {
      setLoadError(true)
    }
  }

  const discard = useDiscardConfirm(
    path !== (file?.path ?? '') ||
      mode !== (file?.mode ?? DEFAULT_MODE) ||
      content !== (file?.content ?? '') ||
      secret !== (file?.secret ?? false) ||
      restart,
    onClose,
  )

  const pathError = path.startsWith('/') ? null : t('validation.path')
  const modeError = MODE_PATTERN.test(mode) ? null : t('validation.mode')
  const invalid = pathError !== null || modeError !== null

  function submit(e: React.FormEvent) {
    e.preventDefault()
    if (invalid) return
    put.mutate(
      { path: path.trim(), content, mode, secret, restart },
      {
        onSuccess: () => {
          toast.add({ title: t('toast.saved'), type: 'success' })
          onClose()
        },
        onError: (error) =>
          toast.add({
            title: t('toast.saveFailed'),
            description: error.message,
            type: 'error',
          }),
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => (open ? undefined : discard.requestClose())}
      size="md"
      focusBody
    >
      <form onSubmit={submit} className="space-y-3">
        <ModalHeader>
          <DialogTitle>
            {file ? t('dialog.editTitle') : t('dialog.addTitle')}
          </DialogTitle>
          <DialogDescription>{t('dialog.description')}</DialogDescription>
        </ModalHeader>
        <div className="flex flex-col gap-3 sm:flex-row">
          <div className="flex-1 space-y-1">
            <Label htmlFor={`${id}-path`}>{t('dialog.path')}</Label>
            <Input
              id={`${id}-path`}
              value={path}
              onChange={(e) => setPath(e.target.value)}
              disabled={file !== null}
              className="font-mono"
              placeholder={t('dialog.pathPlaceholder')}
              aria-invalid={pathError !== null && path.length > 0}
            />
          </div>
          <div className="space-y-1 sm:w-28">
            <Label htmlFor={`${id}-mode`}>{t('dialog.mode')}</Label>
            <Input
              id={`${id}-mode`}
              value={mode}
              onChange={(e) => setMode(e.target.value)}
              className="font-mono"
              placeholder={t('dialog.modePlaceholder')}
              aria-invalid={modeError !== null}
            />
          </div>
        </div>
        {modeError ? (
          <p className="text-xs text-destructive">{modeError}</p>
        ) : null}
        <div className="space-y-1">
          <div className="flex items-center justify-between gap-2">
            <Label htmlFor={`${id}-content`}>{t('dialog.content')}</Label>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => picker.current?.click()}
            >
              <UploadGlassIcon size="1.4em" />
              {t('dialog.loadFile')}
            </Button>
            <input
              ref={picker}
              type="file"
              className="hidden"
              data-testid="app-file-picker"
              onChange={(e) => {
                void loadFile(e.target.files?.[0])
                e.target.value = ''
              }}
            />
          </div>
          <Textarea
            id={`${id}-content`}
            value={content}
            onChange={(e) => setContent(e.target.value)}
            rows={8}
            spellCheck={false}
            className="font-mono"
          />
          {loadError ? (
            <p role="alert" className="text-xs text-destructive">
              {t('dialog.loadNotText')}
            </p>
          ) : null}
          {file?.redacted ? (
            <p className="text-xs text-muted-foreground">
              {t('dialog.contentRedactedHint')}
            </p>
          ) : null}
        </div>
        <div className="space-y-2">
          <div className="flex items-start gap-2">
            <Checkbox
              id={`${id}-secret`}
              checked={secret}
              onCheckedChange={(v) => setSecret(v === true)}
            />
            <div className="space-y-0.5">
              <Label htmlFor={`${id}-secret`}>{t('dialog.secret')}</Label>
              <p className="text-xs text-muted-foreground">
                {t('dialog.secretHelp')}
              </p>
            </div>
          </div>
          <div className="flex items-center gap-2">
            <Checkbox
              id={`${id}-restart`}
              checked={restart}
              onCheckedChange={(v) => setRestart(v === true)}
            />
            <Label htmlFor={`${id}-restart`}>{t('dialog.restart')}</Label>
          </div>
        </div>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={discard.requestClose}
          >
            {t('dialog.cancel')}
          </Button>
          <Button type="submit" disabled={put.isPending || invalid}>
            {put.isPending ? t('dialog.saving') : t('dialog.save')}
          </Button>
        </ModalFooter>
      </form>
      {discard.node}
    </ModalShell>
  )
}

function DeleteDialog({
  appName,
  file,
  onClose,
}: {
  appName: string
  file: AppFile
  onClose: () => void
}) {
  const { t } = useTranslation('appFiles')
  const id = useId()
  const del = useDeleteAppFile(appName)
  const [restart, setRestart] = useState(false)

  function confirm() {
    del.mutate(
      { path: file.path, restart },
      {
        onSuccess: () => {
          toast.add({ title: t('toast.deleted'), type: 'success' })
          onClose()
        },
        onError: (error) =>
          toast.add({
            title: t('toast.deleteFailed'),
            description: error.message,
            type: 'error',
          }),
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => (open ? undefined : onClose())}
      size="sm"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('deleteDialog.title')}</DialogTitle>
          <DialogDescription>
            {t('deleteDialog.description', { path: file.path })}
          </DialogDescription>
        </ModalHeader>
        <div className="flex items-center gap-2">
          <Checkbox
            id={`${id}-restart`}
            checked={restart}
            onCheckedChange={(v) => setRestart(v === true)}
          />
          <Label htmlFor={`${id}-restart`}>{t('deleteDialog.restart')}</Label>
        </div>
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('dialog.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={del.isPending}
            onClick={confirm}
          >
            {del.isPending
              ? t('deleteDialog.deleting')
              : t('deleteDialog.confirm')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
