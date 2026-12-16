import { useRef, useState } from 'react'
import {
  CircleAlertGlassIcon,
  UploadGlassIcon,
  FolderGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useWriteContainerFile } from '@/queries/containerFileMutations'
import { NewFolderDialog } from './ContainerFileDialogs'

export function ContainerFileToolbar({
  app,
  dir,
  names,
}: {
  app: string
  dir: string
  names: string[]
}) {
  const t = useUntypedNamespaceT('containerManager')
  const input = useRef<HTMLInputElement>(null)
  const [newFolder, setNewFolder] = useState(false)
  const [replace, setReplace] = useState<File | null>(null)
  const upload = useWriteContainerFile(app)

  function send(file: File) {
    upload.mutate(
      { path: `${dir === '/' ? '' : dir}/${file.name}`, body: file },
      { onSettled: () => setReplace(null) },
    )
  }

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          writeAction
          disabled={upload.isPending}
          onClick={() => input.current?.click()}
        >
          <UploadGlassIcon size="1.4em" />
          {upload.isPending ? t('files.uploading') : t('files.upload')}
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          writeAction
          onClick={() => setNewFolder(true)}
        >
          <FolderGlassIcon size="1.4em" />
          {t('files.newFolder')}
        </Button>
        <input
          ref={input}
          type="file"
          className="sr-only"
          tabIndex={-1}
          aria-label={t('files.upload')}
          onChange={(event) => {
            const file = event.target.files?.[0]
            event.target.value = ''
            if (!file) return
            upload.reset()
            if (names.includes(file.name)) setReplace(file)
            else send(file)
          }}
        />
      </div>
      {upload.isError ? (
        <Alert variant="destructive">
          <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
          <AlertDescription>{upload.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {newFolder ? (
        <NewFolderDialog
          app={app}
          dir={dir}
          onClose={() => setNewFolder(false)}
        />
      ) : null}
      {replace ? (
        <ConfirmDialog
          open
          onOpenChange={(open) => (open ? undefined : setReplace(null))}
          title={t('files.replaceTitle', { name: replace.name })}
          description={t('files.replaceHint')}
          confirmLabel={t('files.replace')}
          pendingLabel={t('files.uploading')}
          tone="destructive"
          pending={upload.isPending}
          onConfirm={() => send(replace)}
        />
      ) : null}
    </div>
  )
}

// ref: 005e34137e13
