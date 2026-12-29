import { useState, type FormEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon, FilesGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatSize } from '@/lib/format'
import {
  fetchLogRange,
  RANGE_MAX_BYTES,
  RangeTooLargeError,
} from '@/lib/logArchiveRange'
import { saveBlobAs } from '@/lib/visitorsExport'
import { logArchiveDownloadUrl, useLogArchiveObjects } from '../queries/storage'

function RangeDownload({
  appName,
  targetId,
}: Readonly<{ appName: string; targetId: string }>) {
  const { t } = useTranslation('storage')
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [grep, setGrep] = useState('')
  const fromMs = new Date(from).getTime()
  const toMs = new Date(to).getTime()
  const bad = fromMs >= toMs

  const download = useMutation({
    mutationFn: async () => {
      const got = await fetchLogRange({
        target: targetId,
        app: appName,
        fromMs,
        toMs,
        grep,
      })
      if (got.lines > 0) saveBlobAs(got.blob, `${appName}-logs.ndjson`)
      return got.lines
    },
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    download.mutate()
  }

  const field = (
    id: string,
    label: string,
    type: string,
    value: string,
    set: (v: string) => void,
  ) => (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type={type}
        value={value}
        onChange={(e) => {
          download.reset()
          set(e.target.value)
        }}
      />
    </div>
  )

  return (
    <form onSubmit={submit} className="space-y-2">
      <div className="flex flex-wrap items-end gap-3">
        {field(
          'log-range-from',
          t('archiveObjects.from'),
          'datetime-local',
          from,
          setFrom,
        )}
        {field(
          'log-range-to',
          t('archiveObjects.to'),
          'datetime-local',
          to,
          setTo,
        )}
        {field(
          'log-range-grep',
          t('archiveObjects.grep'),
          'text',
          grep,
          setGrep,
        )}
        <Button
          type="submit"
          variant="outline"
          disabled={!from || !to || bad || download.isPending}
        >
          {download.isPending
            ? t('archiveObjects.running')
            : t('archiveObjects.range')}
        </Button>
      </div>
      {bad ? (
        <p role="alert" className="text-sm text-destructive">
          {t('archiveObjects.badRange')}
        </p>
      ) : null}
      {download.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {download.error instanceof RangeTooLargeError
            ? t('archiveObjects.tooLarge', {
                size: formatSize(RANGE_MAX_BYTES),
              })
            : download.error.message}
        </p>
      ) : null}
      {download.isSuccess ? (
        <p role="status" className="text-sm text-muted-foreground">
          {download.data === 0
            ? t('archiveObjects.noLines')
            : t('archiveObjects.saved', { count: download.data })}
        </p>
      ) : null}
    </form>
  )
}

// Archived objects for one app (or all apps) in a destination, each
// downloadable as the raw gzip NDJSON the archiver wrote.
export function LogArchiveObjects({
  appName,
  targetId,
}: {
  appName: string
  targetId: string
}) {
  const { t } = useTranslation('storage')
  const objects = useLogArchiveObjects(targetId, appName)
  const rows = objects.data?.pages.flatMap((p) => p.objects) ?? []

  return (
    <section
      aria-labelledby={`archive-objects-${appName}`}
      className="space-y-3"
    >
      <h2
        id={`archive-objects-${appName}`}
        className="flex items-center gap-2 text-sm font-semibold text-foreground"
      >
        <FilesGlassIcon className="size-5" aria-hidden="true" />
        {t('archiveObjects.title')}
      </h2>
      {appName !== '' && targetId !== '' ? (
        <RangeDownload
          key={`${targetId}/${appName}`}
          appName={appName}
          targetId={targetId}
        />
      ) : null}
      {objects.isPending ? (
        <ListSkeleton rows={3} />
      ) : objects.isError && !objects.data ? (
        <p role="alert" className="text-sm text-destructive">
          {objects.error.message}
        </p>
      ) : rows.length === 0 && !objects.hasNextPage ? (
        <p className="text-sm text-muted-foreground">
          {t('archiveObjects.empty')}
        </p>
      ) : (
        <ul className="rounded-lg border border-border">
          {rows.map((o) => (
            <li
              key={o.key}
              className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-3 py-2 text-sm last:border-b-0"
            >
              <TruncatedText
                as="span"
                text={o.key}
                className="min-w-0 truncate font-mono text-xs text-foreground"
              />
              <span className="flex shrink-0 items-center gap-3 text-muted-foreground">
                {formatSize(o.size)}
                <a
                  href={logArchiveDownloadUrl(targetId, o.key)}
                  download
                  className="inline-flex items-center gap-1 text-foreground underline-offset-4 hover:underline"
                >
                  <DownloadGlassIcon className="size-5" aria-hidden="true" />
                  {t('archiveObjects.download')}
                </a>
              </span>
            </li>
          ))}
        </ul>
      )}
      {objects.isError && objects.data ? (
        <p role="alert" className="text-sm text-destructive">
          {objects.error.message}
        </p>
      ) : null}
      {objects.hasNextPage ? (
        <Button
          type="button"
          variant="outline"
          disabled={objects.isFetchingNextPage}
          onClick={() => void objects.fetchNextPage()}
        >
          {t('archiveObjects.loadMore')}
        </Button>
      ) : null}
    </section>
  )
}
