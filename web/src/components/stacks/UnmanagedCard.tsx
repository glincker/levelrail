import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { iacUnmanagedQueryOptions } from '../../queries/iacUnmanaged'
import { projectListQueryOptions } from '../../queries/projects'
import { AdoptStackDialog } from './AdoptStackDialog'

const CHIP =
  'inline-flex items-center gap-1.5 rounded-md border border-border px-2 py-1 text-sm text-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

export default function UnmanagedCard() {
  const { t } = useTranslation('stacks')
  const { t: ta } = useTranslation('stackApply')
  const { data, isError, error, refetch } = useQuery(iacUnmanagedQueryOptions())
  const projects = useQuery({ ...projectListQueryOptions(), retry: false })
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set())
  const [open, setOpen] = useState(false)

  if (isError) {
    return (
      <LoadError
        title={t('unmanaged.failed')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (!data) return null
  const count = data.apps.length + data.databases.length
  const apps = data.apps.filter((a) => picked.has(`app:${a.name}`))
  const databases = data.databases.filter((d) => picked.has(`db:${d.name}`))
  const selected = apps.length + databases.length
  const projectId = [...apps, ...databases].find(
    (r) => r.project_id,
  )?.project_id

  function toggle(key: string, on: boolean) {
    setPicked((prev) => {
      const next = new Set(prev)
      if (on) next.add(key)
      else next.delete(key)
      return next
    })
  }

  function pick(key: string, name: string) {
    return (
      <Checkbox
        aria-label={ta('adopt.select', { name })}
        checked={picked.has(key)}
        onCheckedChange={(on) => {
          toggle(key, on)
        }}
      />
    )
  }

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
            <li key={`app:${a.name}`} className="flex items-center gap-1.5">
              {pick(`app:${a.name}`, a.name)}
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
            <li key={`db:${d.name}`} className="flex items-center gap-1.5">
              {pick(`db:${d.name}`, d.name)}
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
      {selected > 0 ? (
        <Button
          type="button"
          size="sm"
          onClick={() => {
            setOpen(true)
          }}
        >
          {ta('adopt.buttonCount', { count: selected })}
        </Button>
      ) : null}
      <AdoptStackDialog
        open={open}
        onClose={() => {
          setOpen(false)
        }}
        selection={{
          apps: [...new Set(apps.map((a) => a.app || a.name))],
          databases: databases.map((d) => d.name),
        }}
        defaultProject={
          projects.data?.find((p) => p.id === projectId)?.name ?? ''
        }
      />
    </section>
  )
}

// ref: 4d2550d62579
