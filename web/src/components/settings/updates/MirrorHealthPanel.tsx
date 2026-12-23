import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useMirrorHealth, type MirrorHealth } from './useMirrorHealth'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

function statusOf(m: MirrorHealth): 'ok' | 'behind' | 'down' {
  if (!m.ok) return 'down'
  return m.behind ? 'behind' : 'ok'
}

export function MirrorHealthPanel() {
  const { t } = useTranslation('mirrorHealth')
  const query = useMirrorHealth()
  const mirrors = query.data?.mirrors ?? []

  return (
    <section className="space-y-2" aria-label={t('title')}>
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-medium">{t('title')}</h3>
        <div className="flex items-center gap-2">
          {query.data?.channel ? (
            <span className="text-xs text-muted-foreground">
              {t('channel', { channel: query.data.channel })}
            </span>
          ) : null}
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="size-7"
            aria-label={t('refresh')}
            disabled={query.isFetching}
            onClick={() => void query.refetch()}
          >
            <RefreshCwGlassIcon className="size-4" aria-hidden="true" />
          </Button>
        </div>
      </div>
      {query.isPending ? (
        <Skeleton className="h-16 w-full" />
      ) : query.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('loadError')}
        </p>
      ) : mirrors.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
      ) : (
        <ul className="divide-y divide-border">
          {mirrors.map((m) => {
            const status = statusOf(m)
            return (
              <li
                key={m.entry}
                className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5 text-sm"
              >
                <code className="min-w-0 flex-1 truncate font-mono text-xs">
                  <ClipReveal text={m.entry} />
                  {m.entry}
                </code>
                {m.tag ? (
                  <span className="font-mono text-xs">{m.tag}</span>
                ) : null}
                <span className="text-xs text-muted-foreground">
                  {t('latency', { ms: m.latency_ms })}
                </span>
                <Badge variant={status === 'ok' ? 'success' : 'outline'}>
                  {t(`status.${status}`)}
                </Badge>
                {m.error ? (
                  <TruncatedText
                    as="span"
                    text={m.error}
                    className="w-full truncate text-xs text-destructive"
                  />
                ) : null}
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

// ref: 2cf18d38b6d5
