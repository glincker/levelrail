import { useState } from 'react'
import {
  ChevronRightGlassIcon,
  CircleAlertGlassIcon,
  DownloadGlassIcon,
  FileGlassIcon,
  FolderGlassIcon,
  PencilGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatBytes, formatDate } from '@/lib/format'
import {
  containerFileDownloadUrl,
  useContainerFiles,
  type ContainerFileEntry,
} from '@/queries/containerFiles'
import { DeletePathDialog, EditFileDialog } from './ContainerFileDialogs'
import { ContainerFileToolbar } from './ContainerFileToolbar'
import { TruncatedText } from '@/components/ui/TruncatedText'

function joinPath(dir: string, name: string): string {
  return dir === '/' ? `/${name}` : `${dir}/${name}`
}

function Breadcrumb({
  path,
  onNavigate,
}: {
  path: string
  onNavigate: (p: string) => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const parts = path.split('/').filter(Boolean)
  return (
    <nav
      aria-label={t('files.breadcrumb')}
      className="flex flex-wrap items-center gap-1 font-mono text-sm"
    >
      <button
        type="button"
        className="rounded px-1 hover:bg-muted"
        onClick={() => onNavigate('/')}
      >
        /
      </button>
      {parts.map((part, idx) => {
        const target = `/${parts.slice(0, idx + 1).join('/')}`
        return (
          <span key={target} className="flex items-center gap-1">
            <ChevronRightGlassIcon size="1em" />
            <button
              type="button"
              className="rounded px-1 hover:bg-muted"
              onClick={() => onNavigate(target)}
            >
              {part}
            </button>
          </span>
        )
      })}
    </nav>
  )
}

// A partial list can hide a folder, so it must still be reachable by name.
function PathJump({ onOpen }: { onOpen: (p: string) => void }) {
  const t = useUntypedNamespaceT('containerManager')
  const [value, setValue] = useState('')
  return (
    <form
      className="flex items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        const parts = value
          .split('/')
          .filter((p) => p && p !== '.' && p !== '..')
        if (parts.length > 0) onOpen(`/${parts.join('/')}`)
      }}
    >
      <Input
        aria-label={t('files.goToPath')}
        placeholder={t('files.goToPath')}
        value={value}
        onChange={(e) => setValue(e.target.value)}
        className="font-mono"
      />
      <Button type="submit" variant="outline" disabled={!value.trim()}>
        {t('files.go')}
      </Button>
    </form>
  )
}

function FileRow({
  app,
  dir,
  entry,
  onOpen,
}: {
  app: string
  dir: string
  entry: ContainerFileEntry
  onOpen: (p: string) => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const full = joinPath(dir, entry.name)
  const [dialog, setDialog] = useState<'edit' | 'delete' | null>(null)
  return (
    <li className="flex items-center gap-3 px-3 py-2 text-sm">
      {entry.type === 'dir' ? (
        <FolderGlassIcon size="1.4em" />
      ) : (
        <FileGlassIcon size="1.4em" />
      )}
      {entry.type === 'dir' ? (
        <button
          type="button"
          className="min-w-0 flex-1 truncate text-left font-mono font-medium hover:underline"
          onClick={() => onOpen(full)}
        >
          {entry.name}
        </button>
      ) : (
        <TruncatedText
          as="span"
          text={entry.name}
          className="min-w-0 flex-1 truncate font-mono"
        />
      )}
      <span className="w-20 text-right text-muted-foreground">
        {entry.type === 'file' ? formatBytes(entry.size) : ''}
      </span>
      <span className="hidden w-40 text-muted-foreground sm:block">
        {formatDate(entry.mtime, '-')}
      </span>
      {entry.type === 'file' ? (
        <a
          href={containerFileDownloadUrl(app, full)}
          download
          aria-label={t('files.downloadFile', { name: entry.name })}
          className="rounded p-1 hover:bg-muted"
        >
          <DownloadGlassIcon size="1.4em" />
        </a>
      ) : (
        <span className="w-7" />
      )}
      {entry.type === 'file' ? (
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          writeAction
          aria-label={t('files.editFile', { name: entry.name })}
          onClick={() => setDialog('edit')}
        >
          <PencilGlassIcon size="1.4em" />
        </Button>
      ) : (
        <span className="w-7" />
      )}
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        writeAction
        aria-label={t('files.deleteEntry', { name: entry.name })}
        onClick={() => setDialog('delete')}
      >
        <TrashGlassIcon size="1.4em" />
      </Button>
      {dialog === 'edit' ? (
        <EditFileDialog app={app} path={full} onClose={() => setDialog(null)} />
      ) : null}
      {dialog === 'delete' ? (
        <DeletePathDialog
          app={app}
          path={full}
          name={entry.name}
          isDir={entry.type === 'dir'}
          onClose={() => setDialog(null)}
        />
      ) : null}
    </li>
  )
}

function FileList({
  app,
  dir,
  entries,
  onOpen,
}: {
  app: string
  dir: string
  entries: ContainerFileEntry[]
  onOpen: (p: string) => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const [filter, setFilter] = useState('')
  const needle = filter.trim().toLowerCase()
  const shown = needle
    ? entries.filter((e) => e.name.toLowerCase().includes(needle))
    : entries
  return (
    <>
      <Input
        type="search"
        aria-label={t('files.filter')}
        placeholder={t('files.filter')}
        value={filter}
        onChange={(e) => setFilter(e.target.value)}
      />
      {shown.length === 0 ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('files.noMatch')}
        </p>
      ) : (
        <ul className="divide-y divide-border rounded-md border border-border">
          {shown.map((entry) => (
            <FileRow
              key={entry.name}
              app={app}
              dir={dir}
              entry={entry}
              onOpen={onOpen}
            />
          ))}
        </ul>
      )}
    </>
  )
}

export function ContainerFilesSheet({
  app,
  onClose,
}: {
  app: string | null
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const [path, setPath] = useState('/')
  const { data, isLoading, isError, error } = useContainerFiles(
    app ?? '',
    path,
    app !== null,
  )
  return (
    <Sheet
      open={app !== null}
      onOpenChange={(open) => {
        if (!open) {
          setPath('/')
          onClose()
        }
      }}
    >
      <SheetContent className="overflow-y-auto sm:max-w-2xl">
        {app ? (
          <>
            <SheetHeader>
              <SheetTitle className="font-mono">
                {t('files.title', { name: app })}
              </SheetTitle>
              <SheetDescription>{t('files.description')}</SheetDescription>
            </SheetHeader>
            <SheetBody className="space-y-3 px-4 pb-4">
              <Breadcrumb path={path} onNavigate={setPath} />
              {isLoading ? <ListSkeleton rows={5} /> : null}
              {isError ? (
                <Alert variant="destructive">
                  <CircleAlertGlassIcon
                    className="text-tone-danger"
                    size="1.4em"
                  />
                  <AlertDescription>{error.message}</AlertDescription>
                </Alert>
              ) : null}
              {data ? (
                <>
                  <ContainerFileToolbar
                    key={data.path}
                    app={app}
                    dir={data.path}
                    names={data.entries.map((entry) => entry.name)}
                  />
                  {data.entries.length === 0 ? (
                    <p className="text-sm text-muted-foreground">
                      {t('files.empty')}
                    </p>
                  ) : (
                    <FileList
                      key={data.path}
                      app={app}
                      dir={data.path}
                      entries={data.entries}
                      onOpen={setPath}
                    />
                  )}
                  {data.truncated ? (
                    <>
                      <Alert>
                        <AlertDescription>
                          {t('files.partial', { count: data.entries.length })}
                        </AlertDescription>
                      </Alert>
                      <PathJump key={data.path} onOpen={setPath} />
                    </>
                  ) : null}
                </>
              ) : null}
            </SheetBody>
          </>
        ) : null}
      </SheetContent>
    </Sheet>
  )
}

// ref: ea12453240b2
