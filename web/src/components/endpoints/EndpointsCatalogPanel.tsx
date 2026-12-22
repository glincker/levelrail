import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CopyGlassIcon, CheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { COPY_FEEDBACK_MS } from '@/lib/copyFeedback'
import { useEndpointsCatalog } from './useEndpointsCatalog'
import { ClipReveal } from '@/components/ui/ClipReveal'

function CopyUrl({ name, url }: { name: string; url: string }) {
  const { t } = useTranslation('endpointsCatalog')
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url)
      setCopied(true)
      window.setTimeout(() => {
        setCopied(false)
      }, COPY_FEEDBACK_MS)
    } catch {
      setCopied(false)
    }
  }
  return (
    <Button
      type="button"
      size="icon"
      variant="ghost"
      className="size-7"
      aria-label={t('copy', { name })}
      onClick={() => void copy()}
    >
      {copied ? (
        <CheckGlassIcon className="size-4" aria-hidden="true" />
      ) : (
        <CopyGlassIcon className="size-4" aria-hidden="true" />
      )}
    </Button>
  )
}

export function EndpointsCatalogPanel({
  embedded = false,
}: {
  /** Drops the card chrome and title when a settings section supplies them. */
  embedded?: boolean
}) {
  const { t } = useTranslation('endpointsCatalog')
  const query = useEndpointsCatalog()
  const rows = query.data ?? []

  const content = (
    <>
      {query.isPending ? (
        <Skeleton className="h-24 w-full" />
      ) : query.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('loadError')}
        </p>
      ) : rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
      ) : (
        <ul className="divide-y divide-border">
          {rows.map((e) => (
            <li
              key={e.name}
              className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5 text-sm"
            >
              <span className="w-20 font-medium">{e.name}</span>
              <Badge variant="outline">{e.method}</Badge>
              <code className="order-last min-w-0 basis-full truncate font-mono text-xs sm:order-none sm:flex-1 sm:basis-0">
                <ClipReveal text={e.url} />
                {e.url}
              </code>
              <Badge variant={e.auth === 'none' ? 'muted' : 'outline'}>
                {t(e.auth === 'none' ? 'authNone' : 'authToken')}
              </Badge>
              <span className="hidden text-xs text-muted-foreground md:inline">
                {e.use}
              </span>
              <CopyUrl name={e.name} url={e.url} />
            </li>
          ))}
        </ul>
      )}
    </>
  )
  if (embedded) return <div className="px-4 py-3">{content}</div>

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent>{content}</CardContent>
    </Card>
  )
}

// ref: cd8920a17338
