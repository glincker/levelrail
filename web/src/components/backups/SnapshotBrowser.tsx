import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FileTextGlassIcon, FolderGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import {
  backupFolderUrl,
  useBackupFiles,
  useRestoreBackupFile,
} from '../../queries/volumeBackupFiles'
import { ApiError } from '../../lib/apiError'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

type Props = { appName: string; volumeName: string; backupId: string }

function parentDir(dir: string) {
  return dir.split('/').slice(0, -1).join('/')
}

function BrowserBody({ appName, volumeName, backupId }: Props) {
  const { t } = useTranslation('snapshotBrowser')
  const [dir, setDir] = useState('')
  const files = useBackupFiles(appName, volumeName, backupId, dir)
  const restore = useRestoreBackupFile(appName, volumeName, backupId)
  const target = restore.variables?.path
  const exists =
    restore.error instanceof ApiError &&
    restore.error.status === 409 &&
    !restore.variables?.overwrite

  function open(next: string) {
    restore.reset()
    setDir(next)
  }

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-2 text-sm">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={dir === ''}
          onClick={() => {
            open(parentDir(dir))
          }}
        >
          {t('up')}
        </Button>
        <span className="min-w-0 flex-1 truncate font-mono">/{dir}</span>
        {files.data ? (
          <a
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
            href={backupFolderUrl(appName, volumeName, backupId, dir)}
            download
          >
            {t('downloadFolder')}
          </a>
        ) : null}
      </div>
      {files.isLoading ? (
        <p className="text-sm text-muted-foreground">{t('loading')}</p>
      ) : null}
      {files.error ? (
        <p className="text-sm text-destructive">{files.error.message}</p>
      ) : null}
      {files.data && files.data.entries.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
      ) : null}
      <ul className="max-h-80 divide-y divide-border overflow-y-auto">
        {(files.data?.entries ?? []).map((entry) => (
          <li key={entry.path} className="flex items-center gap-2 py-1.5">
            {entry.type === 'dir' ? (
              <>
                <button
                  type="button"
                  className="flex min-w-0 flex-1 items-center gap-2 text-left text-sm hover:underline"
                  onClick={() => {
                    open(entry.path)
                  }}
                >
                  <FolderGlassIcon className="size-5" aria-hidden="true" />
                  <span className="truncate">
                    <ClipReveal text={entry.name} />
                    {entry.name}
                  </span>
                </button>
                <a
                  className={buttonVariants({ variant: 'outline', size: 'sm' })}
                  href={backupFolderUrl(
                    appName,
                    volumeName,
                    backupId,
                    entry.path,
                  )}
                  download
                  aria-label={t('downloadLabel', { path: entry.path })}
                >
                  {t('download')}
                </a>
              </>
            ) : (
              <>
                <span className="flex min-w-0 flex-1 items-center gap-2 text-sm">
                  <FileTextGlassIcon className="size-5" aria-hidden="true" />
                  <TruncatedText
                    as="span"
                    text={entry.name}
                    className="truncate"
                  />
                </span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  aria-label={t('restoreLabel', { path: entry.path })}
                  disabled={restore.isPending}
                  onClick={() => {
                    restore.mutate({ path: entry.path, overwrite: false })
                  }}
                >
                  {t('restore')}
                </Button>
              </>
            )}
          </li>
        ))}
      </ul>
      {files.data?.truncated ? (
        <p className="text-sm text-muted-foreground">{t('truncated')}</p>
      ) : null}
      {exists && target ? (
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span>{t('exists', { path: target })}</span>
          <Button
            type="button"
            variant="destructive"
            size="sm"
            disabled={restore.isPending}
            onClick={() => {
              restore.mutate({ path: target, overwrite: true })
            }}
          >
            {t('replace')}
          </Button>
        </div>
      ) : null}
      {restore.error && !exists ? (
        <p className="text-sm text-destructive">{restore.error.message}</p>
      ) : null}
      {restore.isSuccess && target ? (
        <p className="text-sm" role="status">
          {t('restored', { path: target })}
        </p>
      ) : null}
    </div>
  )
}

export function SnapshotBrowser(props: Props) {
  const { t } = useTranslation('snapshotBrowser')
  const [isOpen, setOpen] = useState(false)
  return (
    <ModalShell
      open={isOpen}
      onOpenChange={setOpen}
      size="md"
      trigger={
        <DialogTrigger render={<Button variant="outline" size="sm" />}>
          <FolderGlassIcon className="size-5" aria-hidden="true" />
          {t('browse')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('title')}</DialogTitle>
          <DialogDescription>{t('description')}</DialogDescription>
        </ModalHeader>
        {isOpen ? <BrowserBody {...props} /> : null}
      </div>
    </ModalShell>
  )
}
