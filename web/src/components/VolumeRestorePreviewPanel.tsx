import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Summary } from '@/components/ui/summary'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatBytes } from '../lib/format'
import {
  useVolumeRestorePreview,
  type RestoreChangeKind,
} from '../queries/volumeRestorePreview'
import { formatNumber } from '../lib/formatDate'

const PAGE_SIZE = 50

const KINDS: { kind: RestoreChangeKind; tone: string }[] = [
  { kind: 'delete', tone: 'text-destructive' },
  { kind: 'overwrite', tone: 'text-tone-warning' },
  { kind: 'add', tone: 'text-foreground' },
]

/** Shows which live files a volume restore would delete, overwrite and add. */
export function VolumeRestorePreviewPanel({
  appName,
  volumeName,
  backupId,
}: {
  appName: string
  volumeName: string
  backupId: string
}) {
  const { t } = useTranslation('backups')
  const [shown, setShown] = useState(PAGE_SIZE)
  const preview = useVolumeRestorePreview(appName, volumeName, backupId)

  if (preview.isPending) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('restoreCompare.loading')}
      </p>
    )
  }
  if (preview.isError) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border p-3 text-sm">
        <p className="min-w-0 text-destructive">
          {t('restoreCompare.failed', { error: preview.error.message })}
        </p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={preview.isFetching}
          onClick={() => {
            void preview.refetch()
          }}
        >
          {t('restoreCompare.retry')}
        </Button>
      </div>
    )
  }

  const p = preview.data
  const changes = p.changes ?? []
  const excluded = p.excluded_paths ?? []
  return (
    <section
      aria-label={t('restoreCompare.title')}
      className="space-y-3 rounded-md border border-border p-3 text-sm"
    >
      <p className="font-medium">{t('restoreCompare.title')}</p>
      <dl className="grid grid-cols-3 gap-2">
        {KINDS.map(({ kind, tone }) => (
          <div key={kind} className="min-w-0">
            <dt className="text-xs text-muted-foreground">
              {t(`restoreCompare.${kind}`)}
            </dt>
            <dd>
              <span
                className={`block text-lg font-medium tabular-nums ${p[kind].files > 0 ? tone : 'text-muted-foreground'}`}
              >
                {formatNumber(p[kind].files)}
              </span>
              <span className="text-xs text-muted-foreground">
                {formatBytes(p[kind].bytes)}
              </span>
            </dd>
          </div>
        ))}
      </dl>
      <p className="text-xs text-muted-foreground">
        {changes.length === 0
          ? t('restoreCompare.same')
          : t('restoreCompare.unchanged', { count: p.unchanged.files })}
      </p>
      {excluded.length > 0 ? (
        <p className="text-tone-warning">
          {t('restoreCompare.leftOut', {
            paths: excluded.join(', '),
            count: p.left_out.files,
            size: formatBytes(p.left_out.bytes),
          })}
        </p>
      ) : null}
      {p.incomplete ? (
        <p className="text-tone-warning">{t('restoreCompare.incomplete')}</p>
      ) : null}
      {changes.length > 0 ? (
        <details>
          <Summary>{t('restoreCompare.showFiles')}</Summary>
          <ul className="mt-2 max-h-56 space-y-1 overflow-y-auto text-xs">
            {changes.slice(0, shown).map((c) => (
              <li key={c.path} className="flex items-center gap-2">
                <span className="w-24 shrink-0 text-muted-foreground">
                  {t(`restoreCompare.${c.change}`)}
                </span>
                <TruncatedText
                  text={c.path}
                  className="min-w-0 flex-1 truncate font-mono"
                />
                <span className="shrink-0 text-muted-foreground tabular-nums">
                  {formatBytes(c.size_bytes)}
                </span>
              </li>
            ))}
          </ul>
          {shown < changes.length ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="mt-2"
              onClick={() => {
                setShown((n) => n + PAGE_SIZE)
              }}
            >
              {t('restoreCompare.showMore')}
            </Button>
          ) : null}
          {p.truncated ? (
            <p className="mt-2 text-xs text-muted-foreground">
              {t('restoreCompare.truncated')}
            </p>
          ) : null}
        </details>
      ) : null}
    </section>
  )
}

// ref: 0ffc285ab70b
