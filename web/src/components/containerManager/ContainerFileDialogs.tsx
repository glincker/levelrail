import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { CircleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { Textarea } from '@/components/ui/textarea'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  fetchContainerFileText,
  useDeleteContainerPath,
  useMakeContainerFolder,
  useWriteContainerFile,
} from '@/queries/containerFileMutations'

function ErrorNote({ message }: { message: string }) {
  return (
    <Alert variant="destructive">
      <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  )
}

function EditorForm({
  app,
  path,
  initial,
  onClose,
  onDirtyChange,
}: {
  app: string
  path: string
  initial: string
  onClose: () => void
  onDirtyChange: (dirty: boolean) => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const [text, setText] = useState(initial)
  const save = useWriteContainerFile(app)
  // A textarea turns CRLF into LF, so restore the file's own line endings.
  const crlf = initial.includes('\r\n')
  return (
    <>
      <Textarea
        aria-label={t('files.contentLabel')}
        className="h-96 max-h-[60vh] field-sizing-fixed font-mono text-sm md:text-sm"
        spellCheck={false}
        value={text}
        onChange={(event) => {
          setText(event.target.value)
          onDirtyChange(event.target.value !== initial.replace(/\r\n/g, '\n'))
        }}
      />
      {save.isError ? <ErrorNote message={save.error.message} /> : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('files.cancel')}
        </Button>
        <Button
          type="button"
          writeAction
          disabled={save.isPending}
          onClick={() => {
            const lf = text.replace(/\r\n/g, '\n')
            save.mutate(
              { path, body: crlf ? lf.replace(/\n/g, '\r\n') : lf },
              { onSuccess: onClose },
            )
          }}
        >
          {save.isPending ? t('files.saving') : t('files.save')}
        </Button>
      </ModalFooter>
    </>
  )
}

export function EditFileDialog({
  app,
  path,
  onClose,
}: {
  app: string
  path: string
  onClose: () => void
}) {
  const [dirty, setDirty] = useState(false)
  const t = useUntypedNamespaceT('containerManager')
  const file = useQuery({
    queryKey: ['container-file-text', app, path],
    queryFn: ({ signal }) => fetchContainerFileText(app, path, signal),
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  return (
    <ModalShell
      open
      onOpenChange={(open) => (open ? undefined : onClose())}
      size="lg"
      focusBody
      keepOpenOnOutsidePress={dirty}
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="font-mono break-all">{path}</DialogTitle>
        </ModalHeader>
        {file.isLoading ? <ListSkeleton rows={5} /> : null}
        {file.isError ? <ErrorNote message={file.error.message} /> : null}
        {file.data === null ? (
          <p className="text-sm text-muted-foreground">{t('files.notText')}</p>
        ) : null}
        {typeof file.data === 'string' ? (
          <EditorForm
            app={app}
            path={path}
            initial={file.data}
            onDirtyChange={setDirty}
            onClose={onClose}
          />
        ) : null}
      </div>
    </ModalShell>
  )
}

export function NewFolderDialog({
  app,
  dir,
  onClose,
}: {
  app: string
  dir: string
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const [name, setName] = useState('')
  const make = useMakeContainerFolder(app)
  const valid =
    name !== '' && name !== '.' && name !== '..' && !name.includes('/')
  return (
    <ModalShell
      open
      onOpenChange={(open) => (open ? undefined : onClose())}
      size="sm"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('files.newFolder')}</DialogTitle>
        </ModalHeader>
        <form
          className="space-y-3"
          onSubmit={(event) => {
            event.preventDefault()
            if (!valid) return
            make.mutate(
              { path: `${dir === '/' ? '' : dir}/${name}` },
              { onSuccess: onClose },
            )
          }}
        >
          <div className="space-y-1.5">
            <Label htmlFor="container-folder-name">
              {t('files.folderName')}
            </Label>
            <Input
              id="container-folder-name"
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </div>
          {make.isError ? <ErrorNote message={make.error.message} /> : null}
          <ModalFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('files.cancel')}
            </Button>
            <Button
              type="submit"
              writeAction
              disabled={!valid || make.isPending}
            >
              {t('files.create')}
            </Button>
          </ModalFooter>
        </form>
      </div>
    </ModalShell>
  )
}

export function DeletePathDialog({
  app,
  path,
  name,
  isDir,
  onClose,
}: {
  app: string
  path: string
  name: string
  isDir: boolean
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const [recursive, setRecursive] = useState(false)
  const remove = useDeleteContainerPath(app)
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => (open ? undefined : onClose())}
      title={t('files.deleteTitle', { name })}
      description={t(isDir ? 'files.deleteFolderHint' : 'files.deleteFileHint')}
      confirmLabel={t('files.delete')}
      pendingLabel={t('files.deleting')}
      tone="destructive"
      requireTyped={recursive ? name : undefined}
      pending={remove.isPending}
      error={remove.error?.message}
      onConfirm={() =>
        remove.mutate({ path, recursive }, { onSuccess: onClose })
      }
    >
      {isDir ? (
        <Label className="flex items-center gap-2">
          <Checkbox
            checked={recursive}
            onCheckedChange={(next) => {
              setRecursive(next)
              remove.reset()
            }}
          />
          {t('files.deleteEverything')}
        </Label>
      ) : null}
    </ConfirmDialog>
  )
}

// ref: 4b534629c890
