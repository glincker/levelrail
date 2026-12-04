import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { iacUnmanagedQueryOptions } from '../../queries/iacUnmanaged'

const CHIP =
  'inline-flex items-center gap-1.5 rounded-md border border-border px-2 py-1 text-sm text-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

export default function UnmanagedCard() {
  const { t } = useTranslation('stacks')
  const { data, isError } = useQuery(iacUnmanagedQueryOptions())

  if (isError) {
    return <p className="text-sm text-destructive">{t('unmanaged.failed')}</p>
  }
  if (!data) return null
  const count = data.apps.length + data.databases.length

  return (
    <section
      aria-labelledby="unmanaged-heading"
      className="space-y-2 rounded-lg border border-border bg-card p-4"
    >
      <div className="flex flex-wrap items-baseline gap-2">
        <h2
          id="unmanaged-heading"
          className="text-sm font-medium text-foreground"
        >
          {t('unmanaged.title')}
        </h2>
        <Badge variant="muted">{count}</Badge>
        <p className="text-xs text-muted-foreground">
          {count === 0 ? t('unmanaged.none') : t('unmanaged.description')}
        </p>
      </div>
      {count > 0 ? (
        <ul className="flex max-h-40 flex-wrap gap-2 overflow-y-auto p-0.5">
          {data.apps.map((a) => (
            <li key={`app:${a.name}`}>
              <Link
                to="/apps/$name/overview"
                params={{ name: a.app || a.name }}
                className={CHIP}
              >
                {a.name}
                <span className="text-xs text-muted-foreground">
                  {t('unmanaged.app')}
                </span>
              </Link>
            </li>
          ))}
          {data.databases.map((d) => (
            <li key={`db:${d.name}`}>
              <Link
                to="/databases/$name/overview"
                params={{ name: d.name }}
                className={CHIP}
              >
                {d.name}
                <span className="text-xs text-muted-foreground">
                  {d.engine}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

// ref: 4d2550d62579
