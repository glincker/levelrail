import { lazy, Suspense, useState } from 'react'
import { BellGlassIcon, DownloadGlassIcon } from '@thesvg/ui-react'
import { Button } from '../ui/button'
import { toast } from '../ui/toast'
import {
  useLogExport,
  type AllLogEntry,
  type AllLogSearchParams,
  type LogExportFormat,
} from '../../queries/logSearchAll'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

// The dialog loads only when the action is used.
const LogDialog = lazy(() =>
  import('../CreateLogAlertDialog').then((m) => ({
    default: m.CreateLogAlertDialog,
  })),
)

const FORMATS: LogExportFormat[] = ['csv', 'ndjson', 'text']

function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

/** Export and alert actions for the search that produced the shown results. */
export function SearchResultActions({
  params,
  entries,
}: {
  params: AllLogSearchParams
  entries: AllLogEntry[]
}) {
  const t = useUntypedNamespaceT('logSearchAll')
  const exporter = useLogExport()
  const [alertOpen, setAlertOpen] = useState(false)
  // Alert rules watch app logs only, and need a phrase or a level to match.
  const apps = [
    ...new Set(entries.filter((e) => e.source === 'app').map((e) => e.app)),
  ].sort()
  const alertBlocked =
    apps.length === 0
      ? t('alertNeedsApps')
      : !params.q && !params.level
        ? t('alertNeedsFilter')
        : ''

  const download = (format: LogExportFormat) => {
    exporter.mutate(
      { params, format },
      {
        onSuccess: (file) => {
          saveBlob(file.blob, file.filename)
          if (file.truncated) {
            toast.add({ title: t('exportTruncated'), type: 'info' })
          }
          if (file.appsSkipped > 0) {
            toast.add({
              title: t('skipped', { count: file.appsSkipped }),
              type: 'info',
            })
          }
        },
      },
    )
  }

  return (
    <div className="flex flex-wrap items-center gap-2 border-b border-border/50 px-(--card-spacing) py-2">
      <span className="inline-flex items-center gap-1 text-sm text-muted-foreground">
        <DownloadGlassIcon className="size-4" />
        {t('export')}
      </span>
      {FORMATS.map((f) => (
        <Button
          key={f}
          type="button"
          variant="outline"
          size="sm"
          disabled={exporter.isPending}
          aria-label={t('exportAs', { format: t(`format.${f}`) })}
          onClick={() => download(f)}
        >
          {t(`format.${f}`)}
        </Button>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={alertBlocked !== ''}
        aria-describedby={alertBlocked ? 'log-search-alert-reason' : undefined}
        onClick={() => setAlertOpen(true)}
      >
        <BellGlassIcon className="size-4" />
        {t('alert')}
      </Button>
      {alertBlocked ? (
        <span
          id="log-search-alert-reason"
          className="text-sm text-muted-foreground"
        >
          {alertBlocked}
        </span>
      ) : null}
      {exporter.isError ? (
        <p role="alert" className="w-full text-sm text-destructive">
          {exporter.error.message}
        </p>
      ) : null}
      {alertOpen ? (
        <Suspense fallback={null}>
          <LogDialog
            apps={apps}
            open={alertOpen}
            onOpenChange={setAlertOpen}
            defaults={{
              name: params.q || undefined,
              query: params.q || undefined,
              level: params.level || undefined,
            }}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

// ref: b60976c13788
