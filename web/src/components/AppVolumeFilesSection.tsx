import { NativeSelect } from '@/components/ui/native-select'
import { EmptyState } from '@/components/ui/empty-state'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowUpGlassIcon,
  DownloadGlassIcon,
  FileGlassIcon,
  FolderGlassIcon,
  PencilGlassIcon,
  TrashGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  useDeleteVolumeFile,
  useUploadVolumeFile,
  useVolumeFiles,
  volumeFileDownloadURL,
} from '../queries/volumeFiles'
import type { AppVolume } from '../types/appDetail'
import { VolumeFileEditor } from './VolumeFileEditor'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Text edits go through the whole-file PUT, so keep them to small files.
const EDIT_MAX_BYTES = 256 * 1024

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
  const [editing, setEditing] = useState<string | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const { data, isLoading, error } = useVolumeFiles(appName, volumeName, dir)
  const upload = useUploadVolumeFile(appName, volumeName)
  const remove = useDeleteVolumeFile(appName, volumeName)
  const failure = error ?? upload.error ?? remove.error

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="outline"
          size="sm"
          disabled={dir === ''}
          onClick={() => setDir(parentOf(dir))}
        >
          <ArrowUpGlassIcon size="1.4em" aria-hidden />
          {t('volumeFiles.up')}
        </Button>
        <span className="font-mono text-xs text-muted-foreground">/{dir}</span>
        <input
          ref={fileInput}
          type="file"
          className="sr-only"
          aria-label={t('volumeFiles.upload')}
          onChange={(e) => {
            const file = e.target.files?.[0]
            if (file) {
              upload.mutate({
                path: dir ? `${dir}/${file.name}` : file.name,
                file,
              })
            }
            e.target.value = ''
          }}
        />
        <Button
          size="sm"
          className="ml-auto"
          disabled={upload.isPending}
          onClick={() => fileInput.current?.click()}
        >
          <UploadGlassIcon size="1.4em" aria-hidden />
          {t('volumeFiles.upload')}
        </Button>
      </div>
      {failure ? (
        <p role="alert" className="text-sm text-destructive">
          {failure.message}
        </p>
      ) : null}
      {editing ? (
        <VolumeFileEditor
          appName={appName}
          volumeName={volumeName}
          path={editing}
          onClose={() => setEditing(null)}
        />
      ) : null}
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
      ) : (
        <ul className="divide-y rounded-lg border">
          {data?.entries.map((e) => (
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
                  onClick={() => setDir(e.path)}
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
              <span className="ml-auto shrink-0 font-mono text-xs text-muted-foreground">
                {e.type === 'file' ? e.size : e.type}
              </span>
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
                      onClick={() => setEditing(e.path)}
                    >
                      <PencilGlassIcon size="1.4em" aria-hidden />
                    </Button>
                  ) : null}
                  <Button
                    variant={confirming === e.path ? 'destructive' : 'ghost'}
                    size="sm"
                    aria-label={t('volumeFiles.delete', { name: e.name })}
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
