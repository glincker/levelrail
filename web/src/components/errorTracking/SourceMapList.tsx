import { useTranslation } from 'react-i18next'
import { FileCodeGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { CommandBlock } from '@/components/ui/code-block'
import { EmptyState } from '@/components/ui/empty-state'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { useBrand } from '@/hooks/useBrand'
import { cliCommand } from '../../lib/cliCommand'
import { formatSize } from '../../lib/format'
import { formatDateTime } from '../../lib/formatDate'
import {
  groupSourceMaps,
  sourceMapUploadArgs,
  usableRelease,
} from '../../lib/sourceMaps'
import { useSourceMaps } from '../../queries/errorSourceMaps'
import { TruncatedText } from '@/components/ui/TruncatedText'

/** SourceMapList shows what is uploaded per release, with the upload command when nothing is. */
export function SourceMapList({
  app,
  latestRelease,
}: {
  app: string
  latestRelease?: string
}) {
  const { t } = useTranslation('errors')
  const brand = useBrand()
  const query = useSourceMaps(app)
  const releases = groupSourceMaps(query.data ?? [])
  const largest = Math.max(1, ...releases.map((r) => r.sizeBytes))
  const latest = usableRelease(latestRelease)
  const missing = latest !== null && !releases.some((r) => r.release === latest)
  const command = cliCommand(brand, sourceMapUploadArgs(app, latest))

  return (
    <Card>
      <CardHeader className="flex flex-wrap items-center justify-between gap-2">
        <CardTitle>{t('sourceMaps.title')}</CardTitle>
        {missing && releases.length > 0 ? (
          <Badge variant="warning">
            {t('sourceMaps.missing', { release: latest })}
          </Badge>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-3">
        {query.isPending ? <ListSkeleton rows={2} /> : null}
        {query.error ? (
          <Alert variant="destructive">
            <AlertDescription>
              {t('sourceMaps.loadError', { message: query.error.message })}
            </AlertDescription>
          </Alert>
        ) : null}
        {query.data && releases.length === 0 ? (
          <EmptyState
            compact
            icon={<FileCodeGlassIcon className="size-5" />}
            title={t('sourceMaps.emptyTitle')}
            description={t('sourceMaps.emptyBody')}
          />
        ) : null}
        {releases.length > 0 ? (
          <ul className="divide-y divide-border">
            {releases.map((r) => (
              <li
                key={r.release}
                className="grid grid-cols-1 items-start gap-2 py-2 text-sm sm:grid-cols-[minmax(0,1fr)_8rem_auto] sm:gap-4"
              >
                <div className="min-w-0">
                  <TruncatedText
                    as="p"
                    text={r.release}
                    className="truncate font-mono font-medium"
                  />
                  <InlineDisclosure
                    summary={t('sourceMaps.files', { count: r.files.length })}
                  >
                    <ul className="space-y-0.5 font-mono text-xs text-muted-foreground">
                      {r.files.map((f) => (
                        <li key={f.file} className="break-all">
                          {f.file} ({formatSize(f.size_bytes)})
                        </li>
                      ))}
                    </ul>
                  </InlineDisclosure>
                </div>
                <div className="space-y-1">
                  <span className="text-xs tabular-nums">
                    {formatSize(r.sizeBytes)}
                  </span>
                  <svg
                    aria-hidden="true"
                    viewBox="0 0 100 6"
                    preserveAspectRatio="none"
                    className="h-1.5 w-full"
                  >
                    <rect width={100} height={6} className="fill-muted" />
                    <rect
                      width={(r.sizeBytes / largest) * 100}
                      height={6}
                      className="fill-tone-info-solid"
                    />
                  </svg>
                </div>
                <span className="text-xs whitespace-nowrap text-muted-foreground">
                  {formatDateTime(r.uploadedNs / 1_000_000)}
                </span>
              </li>
            ))}
          </ul>
        ) : null}
        {query.data && (releases.length === 0 || missing) ? (
          <CommandBlock wrap code={command} />
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 06b64f42c6f0
