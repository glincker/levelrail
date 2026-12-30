import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { RoleGate } from '@/components/ui/RoleGate'
import { StatusBadge } from '@/components/ui/status-badge'
import { ApiError } from '../../lib/apiError'
import {
  useApiChanges,
  useCaptureApiContract,
} from '../../queries/deployChanges'
import { downloadApiDocument } from '../../queries/apiCollection'
import { useApiMutation } from '../../queries/useApiMutation'

function DownloadDocument({
  appName,
  deployId,
}: Readonly<{ appName: string; deployId: string }>) {
  const { t } = useTranslation('deployChanges')
  const download = useApiMutation({
    fn: () => downloadApiDocument(appName, deployId),
    invalidate: [],
  })
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={download.isPending}
        onClick={() => {
          download.mutate()
        }}
      >
        {download.isPending ? t('api.downloading') : t('api.download')}
      </Button>
      <span aria-live="polite" className="wrap-anywhere text-muted-foreground">
        {download.isError ? download.error.message : null}
      </span>
    </div>
  )
}

/** How the app's API document changed; quiet when there is no document. */
export function ApiChangesCard({
  appName,
  to,
  from,
  canRead = false,
}: Readonly<{
  appName: string
  to: string
  from?: string
  /** The deploy on screen is what runs, so its document can be read now. */
  canRead?: boolean
}>) {
  const { t } = useTranslation('deployChanges')
  const { data, error } = useApiChanges(appName, to, from)
  const capture = useCaptureApiContract(appName)
  if (error) {
    // 404: one side is not a succeeded deploy, so there is nothing to compare.
    if (error instanceof ApiError && error.status === 404) return null
    return (
      <p className="text-xs wrap-anywhere text-muted-foreground">
        {t('api.title')}: {error.message}
      </p>
    )
  }
  if (!data) return null
  if (data.state !== 'compared') {
    if (data.to?.state === 'found')
      return <DownloadDocument appName={appName} deployId={to} />
    if (!canRead || (data.to && data.to.state !== 'none')) return null
    const read = capture.data
    return (
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <span>{t('api.notRead')}</span>
        <RoleGate ability="deploy">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={capture.isPending}
            onClick={() => {
              capture.mutate()
            }}
          >
            {capture.isPending ? t('api.reading') : t('api.read')}
          </Button>
        </RoleGate>
        <span aria-live="polite" className="wrap-anywhere">
          {capture.isError ? capture.error.message : null}
          {read && read.state !== 'found'
            ? (read.message ?? t(`api.side.${read.state}`))
            : null}
        </span>
      </div>
    )
  }
  const changes = data.changes ?? []
  return (
    <section
      aria-label={t('api.title')}
      className="space-y-2 rounded-lg border border-border px-3 py-2"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-semibold text-foreground">
          {t('api.title')}
        </h3>
        {data.breaking > 0 ? (
          <StatusBadge
            tone="danger"
            label={t('api.breakingCount', { value: data.breaking })}
          />
        ) : null}
      </div>
      {changes.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('api.noChanges')}</p>
      ) : (
        <ul className="max-h-80 divide-y divide-border/60 overflow-y-auto">
          {changes.map((c) => (
            <li
              key={`${c.kind}:${c.method}:${c.path}:${c.detail ?? ''}`}
              className="flex flex-wrap items-baseline gap-x-2 py-1.5 text-sm"
            >
              <span className="font-mono break-all">
                {c.method} {c.path}
              </span>
              <span className="text-xs text-muted-foreground">
                {t(`api.kind.${c.kind}`)}
                {c.detail ? `: ${c.detail}` : null}
              </span>
              {c.breaking ? (
                <span className="text-xs font-medium text-tone-danger">
                  {t('api.breaking')}
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      )}
      {data.truncated ? (
        <p className="text-xs text-muted-foreground">{t('api.truncated')}</p>
      ) : null}
      <DownloadDocument appName={appName} deployId={to} />
    </section>
  )
}

// ref: 5f725da84ca7
