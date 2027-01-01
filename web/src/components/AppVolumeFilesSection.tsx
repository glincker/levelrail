import { NativeSelect } from '@/components/ui/native-select'
import { EmptyState } from '@/components/ui/empty-state'
import { Suspense, lazy, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowUpGlassIcon,
  DownloadGlassIcon,
  FileGlassIcon,
  FolderGlassIcon,
  PencilGlassIcon,
  PlusGlassIcon,
  TrashGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { VolumePathBar } from './volumeFiles/VolumePathBar'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  useDeleteVolumeFile,
  useDownloadVolumeFolder,
  useUploadVolumeFile,
  useVolumeFiles,
  volumeFileDownloadURL,
} from '../queries/volumeFiles'
import type { AppVolume } from '../types/appDetail'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { Progress } from '@/components/ui/progress'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { formatSize } from '../lib/format'
import { ApiError } from '../lib/apiError'
import { formatDateTime } from '@/lib/formatDate'

const VolumeFileEditor = lazy(() =>
  import('./VolumeFileEditor').then((m) => ({ default: m.VolumeFileEditor })),
)

const NewVolumeFileDialog = lazy(() =>
  import('./volumeFiles/NewVolumeFileDialog').then((m) => ({
    default: m.NewVolumeFileDialog,
  })),
)

// Text edits go through the whole-file PUT, so keep them to small files.
const EDIT_MAX_BYTES = 256 * 1024

type Upload = { path: string; file: File }
type EditTarget = { path: string; create?: boolean }

function parentOf(dir: string): string {
  const parts = dir.split('/').filter(Boolean)
  return parts.slice(0, -1).join('/')
}

function FilesBrowser({
  appName,
  volumeName,
}: {
  appName: string
  volumeName: string
}) {
  const { t } = useTranslation('backups')
  const [dir, setDir] = useState('')
  const [confirming, setConfirming] = useState<string | null>(null)
  const [editing, setEditing] = useState<EditTarget | null>(null)
  const [dirty, setDirty] = useState(false)
  const [nextEdit, setNextEdit] = useState<EditTarget | null>(null)
  const { t: tCommon } = useTranslation('common')
  const openEditor = (target: EditTarget | null) => {
    setDirty(false)
    setNextEdit(null)
    setEditing(target)
  }
  const requestEdit = (target: EditTarget) => {
    if (target.path === editing?.path) return
    if (dirty) setNextEdit(target)
    else openEditor(target)
  }
  const [replacing, setReplacing] = useState<{
    uploads: Upload[]
    clashes: string[]
  } | null>(null)
  const [filter, setFilter] = useState('')
  const [creating, setCreating] = useState(false)
  const [dragging, setDragging] = useState(false)
  const [waiting, setWaiting] = useState(0)
  const fileInput = useRef<HTMLInputElement>(null)
  const [sending, setSending] = useState({ name: '', percent: 0 })
  const { t: tFiles } = useTranslation('appFiles')
  const { data, isLoading, error } = useVolumeFiles(appName, volumeName, dir)
  const upload = useUploadVolumeFile(appName, volumeName)
  const remove = useDeleteVolumeFile(appName, volumeName)
  const folder = useDownloadVolumeFolder(appName, volumeName)
  const failure = error ?? upload.error ?? remove.error ?? folder.error
  const tooLarge =
    folder.error instanceof ApiError && folder.error.status === 413

  // One at a time, so the progress bar names a single file and a failure stops the rest.
  const send = ([next, ...rest]: Upload[]) => {
    if (!next) return
    setWaiting(rest.length)
    setSending({ name: next.file.name, percent: 0 })
    upload.mutate(
      {
        path: next.path,
        file: next.file,
        onProgress: (fraction) =>
          setSending({
            name: next.file.name,
            percent: Math.round(fraction * 100),
          }),
      },
      { onSuccess: () => send(rest) },
    )
  }

  const offer = (files: File[]) => {
    if (files.length === 0 || upload.isPending) return
    const uploads = files.map((file) => ({
      path: dir ? `${dir}/${file.name}` : file.name,
      file,
    }))
    // The PUT overwrites silently, so a name clash asks first.
    const clashes = files
      .filter((f) => data?.entries.some((x) => x.name === f.name))
      .map((f) => f.name)
    if (clashes.length > 0) {
      setReplacing({ uploads, clashes })
    } else {
      setReplacing(null)
      send(uploads)
    }
  }

  const open = (to: string) => {
    setReplacing(null)
    setFilter('')
    setDir(to)
  }

  const needle = filter.trim().toLowerCase()
  const entries = (data?.entries ?? []).filter((e) =>
    e.name.toLowerCase().includes(needle),
  )

  return (
    <div
      className={
        dragging
          ? 'space-y-3 rounded-lg ring-2 ring-ring ring-offset-2 ring-offset-background'
          : 'space-y-3'
      }
      onDragOver={(e) => {
        if (!e.dataTransfer.types.includes('Files')) return
        e.preventDefault()
        setDragging(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
          setDragging(false)
        }
      }}
      onDrop={(e) => {
        if (!e.dataTransfer.types.includes('Files')) return
        e.preventDefault()
        setDragging(false)
        offer(Array.from(e.dataTransfer.files))
      }}
    >
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="outline"
          size="sm"
          disabled={dir === ''}
          onClick={() => open(parentOf(dir))}
        >
          <ArrowUpGlassIcon size="1.4em" aria-hidden />
          {t('volumeFiles.up')}
        </Button>
        <VolumePathBar dir={dir} onOpen={open} />
        <input
          ref={fileInput}
          type="file"
          multiple
          className="sr-only"
          aria-label={t('volumeFiles.upload')}
          onChange={(e) => {
            offer(Array.from(e.target.files ?? []))
            e.target.value = ''
          }}
        />
        <Button
          variant="outline"
          size="sm"
          className="ml-auto"
          disabled={folder.isPending}
          onClick={() => folder.mutate(dir)}
        >
          <DownloadGlassIcon size="1.4em" aria-hidden />
          {t('volumeFiles.downloadFolder')}
        </Button>
        <Button variant="outline" size="sm" onClick={() => setCreating(true)}>
          <PlusGlassIcon size="1.4em" aria-hidden />
          {t('volumeFiles.newFile')}
        </Button>
        <Button
          size="sm"
          disabled={upload.isPending}
          title={t('volumeFiles.dropHint')}
          onClick={() => fileInput.current?.click()}
        >
          <UploadGlassIcon size="1.4em" aria-hidden />
          {t('volumeFiles.upload')}
        </Button>
      </div>
      {creating ? (
        <Suspense fallback={null}>
          <NewVolumeFileDialog
            appName={appName}
            volumeName={volumeName}
            dir={dir}
            onClose={() => setCreating(false)}
            onPicked={(path, exists) => {
              setCreating(false)
              requestEdit({ path, create: !exists })
            }}
          />
        </Suspense>
      ) : null}
      {data && data.entries.length > 1 ? (
        <Input
          type="search"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          aria-label={t('volumeFiles.filter')}
          placeholder={t('volumeFiles.filter')}
          className="max-w-xs"
        />
      ) : null}
      {upload.isPending ? (
        <div className="space-y-1">
          <p role="status" className="text-xs break-all text-muted-foreground">
            {tFiles('volumes.uploadProgress', sending)}
          </p>
          {waiting > 0 ? (
            <p className="text-xs text-muted-foreground">
              {t('volumeFiles.waiting', { total: waiting })}
            </p>
          ) : null}
          <Progress
            value={sending.percent}
            aria-label={tFiles('volumes.import.progress')}
          />
        </div>
      ) : null}
      {folder.isPending ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('volumeFiles.preparingFolder')}
        </p>
      ) : null}
      {failure ? (
        <p role="alert" className="text-sm text-destructive">
          {failure.message}
        </p>
      ) : null}
      {tooLarge ? (
        <p className="text-xs text-muted-foreground">
          {t('volumeFiles.folderTooLarge')}
        </p>
      ) : null}
      {replacing ? (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-2 rounded-xl border border-tone-warning-border bg-tone-warning-soft p-3 text-sm"
        >
          <span className="min-w-0 flex-1 break-all">
            {replacing.clashes.length === 1
              ? t('volumeFiles.replacePrompt', { name: replacing.clashes[0] })
              : t('volumeFiles.replaceManyPrompt', {
                  total: replacing.clashes.length,
                })}
          </span>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setReplacing(null)}
          >
            {t('volumeFiles.cancel')}
          </Button>
          <Button
            variant="destructive"
            size="sm"
            onClick={() => {
              send(replacing.uploads)
              setReplacing(null)
            }}
          >
            {t('volumeFiles.replace')}
          </Button>
        </div>
      ) : null}
      {editing ? (
        // Keyed by path so typed text never carries over to another file.
        <div key={editing.path} onChange={() => setDirty(true)}>
          <Suspense fallback={null}>
            <VolumeFileEditor
              appName={appName}
              volumeName={volumeName}
              path={editing.path}
              create={editing.create}
              onClose={() => openEditor(null)}
            />
          </Suspense>
        </div>
      ) : null}
      <ConfirmDialog
        open={nextEdit !== null}
        onOpenChange={(open) => {
          if (!open) setNextEdit(null)
        }}
        title={tCommon('unsavedGuard.title')}
        description={tCommon('unsavedGuard.description')}
        confirmLabel={tCommon('unsavedGuard.discard')}
        cancelLabel={tCommon('unsavedGuard.keep')}
        tone="destructive"
        onConfirm={() => openEditor(nextEdit)}
      />
      {isLoading ? (
        <p className="text-sm text-muted-foreground">
          {t('volumeFiles.loading')}
        </p>
      ) : data && data.entries.length === 0 ? (
        <EmptyState
          kind="no-results"
          icon={<FolderGlassIcon className="size-5" aria-hidden="true" />}
          title={t('volumeFiles.empty')}
          description={t('volumeFiles.emptyHint')}
        />
      ) : data && entries.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('volumeFiles.noMatch')}
        </p>
      ) : (
        <ul className="divide-y rounded-lg border">
          {entries.map((e) => (
            <li key={e.path} className="flex items-center gap-2 px-3 py-1.5">
              {e.type === 'dir' ? (
                <FolderGlassIcon aria-hidden className="size-5 shrink-0" />
              ) : (
                <FileGlassIcon aria-hidden className="size-5 shrink-0" />
              )}
              {e.type === 'dir' ? (
                <button
                  type="button"
                  className="min-w-0 truncate text-left text-sm font-medium hover:underline"
                  onClick={() => open(e.path)}
                >
                  {e.name}
                </button>
              ) : (
                <TruncatedText
                  as="span"
                  text={e.name}
                  className="min-w-0 truncate text-sm"
                />
              )}
              <span
                title={
                  e.mod_time ? formatDateTime(new Date(e.mod_time)) : undefined
                }
                className="ml-auto shrink-0 font-mono text-xs text-muted-foreground"
              >
                {e.type === 'file' ? formatSize(e.size) : e.type}
              </span>
              {e.type === 'dir' ? (
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={t('volumeFiles.downloadFolderNamed', {
                    name: e.name,
                  })}
                  disabled={folder.isPending}
                  onClick={() => folder.mutate(e.path)}
                >
                  <DownloadGlassIcon size="1.4em" aria-hidden />
                </Button>
              ) : null}
              {e.type === 'file' ? (
                <>
                  <a
                    href={volumeFileDownloadURL(appName, volumeName, e.path)}
                    download
                    aria-label={t('volumeFiles.download', { name: e.name })}
                    className="text-muted-foreground hover:text-foreground"
                  >
                    <DownloadGlassIcon aria-hidden className="size-5" />
                  </a>
                  {e.size <= EDIT_MAX_BYTES ? (
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={t('volumeFiles.edit', { name: e.name })}
                      onClick={() => requestEdit({ path: e.path })}
                    >
                      <PencilGlassIcon size="1.4em" aria-hidden />
                    </Button>
                  ) : null}
                  <Button
                    variant={confirming === e.path ? 'destructive' : 'ghost'}
                    size="sm"
                    aria-label={t('volumeFiles.delete', { name: e.name })}
                    disabled={remove.isPending}
                    onClick={() => {
                      if (confirming === e.path) {
                        remove.mutate(e.path)
                        setConfirming(null)
                      } else {
                        setConfirming(e.path)
                      }
                    }}
                  >
                    <TrashGlassIcon size="1.4em" aria-hidden />
                    {confirming === e.path ? t('volumeFiles.confirm') : null}
                  </Button>
                </>
              ) : null}
            </li>
          ))}
        </ul>
      )}
      {data?.truncated ? (
        <p className="text-xs text-muted-foreground">
          {t('volumeFiles.truncated')}
        </p>
      ) : null}
    </div>
  )
}

export function AppVolumeFilesSection({
  appName,
  volumes,
  initialVolume = '',
}: {
  appName: string
  volumes: AppVolume[] | null | undefined
  initialVolume?: string
}) {
  const { t } = useTranslation('backups')
  const list = volumes ?? []
  const [picked, setPicked] = useState(initialVolume)
  if (list.length === 0) return null
  const current = list.find((v) => v.name === picked) ?? list[0]
  if (!current) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('volumeFiles.title')}</CardTitle>
        {list.length > 1 ? (
          <NativeSelect
            aria-label={t('volumeFiles.volume')}
            className="w-fit"
            value={current.name}
            onChange={(e) => setPicked(e.target.value)}
          >
            {list.map((v) => (
              <option key={v.name} value={v.name}>
                {v.name}
              </option>
            ))}
          </NativeSelect>
        ) : null}
      </CardHeader>
      <CardContent>
        <FilesBrowser
          key={current.name}
          appName={appName}
          volumeName={current.name}
        />
      </CardContent>
    </Card>
  )
}
