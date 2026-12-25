import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import {
  allAppStopsQueryOptions,
  type AppStopsRow,
} from '../../queries/appStops'

const PAGE_SIZE = 10
const ORDER: AppStopsRow['state'][] = [
  'forced',
  'not_measured',
  'no_data',
  'clean',
]

function Row({ row }: Readonly<{ row: AppStopsRow }>) {
  const { t } = useTranslation('cleanStops')
  const params = { name: row.app }
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 text-sm">
      <span className="min-w-0 flex-1 basis-32">
        <TruncatedText
          as={Link}
          text={row.app}
          className="font-medium underline-offset-4 hover:underline"
          tagProps={{ to: '/apps/$name/services', params }}
        />
      </span>
      <span
        className={cn(
          row.state === 'forced'
            ? 'text-tone-warning'
            : 'text-muted-foreground',
        )}
      >
        {t(`list.${row.state}`, { forced: row.forced, stops: row.stops })}
      </span>
      {row.last_seconds === undefined ? null : (
        <span className="tabular-nums">
          {t('list.seconds', {
            seconds: Math.round(row.last_seconds * 10) / 10,
          })}
        </span>
      )}
      {row.state === 'forced' ? (
        <Link
          to="/apps/$name/services"
          params={params}
          aria-label={t('list.fixName', { app: row.app })}
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          {t('list.fix')}
        </Link>
      ) : null}
    </li>
  )
}

/** How the last stop of every app ended. The fix itself lives on the app. */
export default function AppStopsSection() {
  const { t } = useTranslation('cleanStops')
  const query = useQuery(allAppStopsQueryOptions)
  const [shown, setShown] = useState(PAGE_SIZE)

  if (query.isPending) {
    return (
      <div role="status" aria-label={t('list.loading')}>
        <Skeleton className="h-10 w-full" decorative />
      </div>
    )
  }
  if (query.isError) {
    return (
      <Alert>
        <AlertDescription className="flex flex-wrap items-center gap-3">
          {t('loadError', { error: query.error.message })}
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void query.refetch()}
          >
            {t('list.retry')}
          </Button>
        </AlertDescription>
      </Alert>
    )
  }
  if (query.data.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('list.empty')}</p>
  }

  const rows = [...query.data].sort(
    (a, b) =>
      ORDER.indexOf(a.state) - ORDER.indexOf(b.state) ||
      a.app.localeCompare(b.app),
  )
  return (
    <section
      aria-labelledby="app-stops-title"
      className="grid gap-2 rounded-lg border border-border px-4 py-3"
    >
      <h2 id="app-stops-title" className="text-sm font-medium">
        {t('list.title')}
      </h2>
      <ul className="divide-y divide-border">
        {rows.slice(0, shown).map((row) => (
          <Row key={row.app} row={row} />
        ))}
      </ul>
      {rows.length > shown ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="justify-self-start"
          onClick={() => setShown((n) => n + PAGE_SIZE)}
        >
          {t('list.showMore', { count: rows.length - shown })}
        </Button>
      ) : null}
    </section>
  )
}

// ref: f490d11faaaf
