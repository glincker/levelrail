import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { useAbilities } from '@/hooks/useAbilities'
import { formatBytes } from '@/lib/formatDate'
import {
  useDiskFolders,
  useHostFacts,
  type HostFacts,
} from '../../queries/serverFacts'

/** Root only: what is wrong on the control plane host after a crash. */
export function ServerFactsSection() {
  const { can } = useAbilities()
  return can('root') ? <ServerFacts /> : null
}

function ServerFacts() {
  const { t } = useTranslation('serverFacts')
  const facts = useHostFacts()
  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center gap-2">
        <CardTitle className="text-base">{t('title')}</CardTitle>
        <span className="text-sm text-muted-foreground">
          {t('description')}
        </span>
      </CardHeader>
      <CardContent className="space-y-4">
        {facts.isPending ? <Skeleton className="h-16 w-full" /> : null}
        {facts.error ? (
          <p role="alert" className="text-sm text-destructive">
            {facts.error.message}
          </p>
        ) : null}
        {facts.data ? <Facts facts={facts.data} /> : null}
        <Folders />
      </CardContent>
    </Card>
  )
}

function Facts({ facts }: Readonly<{ facts: HostFacts }>) {
  const { t } = useTranslation('serverFacts')
  const { failed_services: units, conntrack, zombies } = facts
  return (
    <>
      <section className="space-y-1">
        <h3 className="text-sm font-semibold">{t('services.title')}</h3>
        {!units.supported ? (
          <p className="text-sm text-muted-foreground">
            {units.note || t('unsupported')}
          </p>
        ) : units.failed.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('services.none')}</p>
        ) : (
          <ul className="space-y-2">
            {units.failed.map((u) => (
              <li key={u.name} className="text-sm">
                <p className="break-all">
                  <span className="font-mono">{u.name}</span> {u.description}
                </p>
                <code className="text-xs break-all text-muted-foreground">
                  {u.command}
                </code>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section className="space-y-1">
        <h3 className="text-sm font-semibold">{t('conntrack.title')}</h3>
        {!conntrack.supported ? (
          <p className="text-sm text-muted-foreground">{t('unsupported')}</p>
        ) : (
          <>
            <p
              className={
                conntrack.warn
                  ? 'text-sm text-destructive tabular-nums'
                  : 'text-sm tabular-nums'
              }
            >
              {t('conntrack.use', {
                used: conntrack.used,
                limit: conntrack.limit,
                percent: conntrack.percent,
              })}
            </p>
            {conntrack.fix ? (
              <p className="text-xs break-words text-muted-foreground">
                {conntrack.fix}
              </p>
            ) : null}
          </>
        )}
      </section>
      <section className="space-y-1">
        <h3 className="text-sm font-semibold">{t('zombies.title')}</h3>
        {!zombies.supported ? (
          <p className="text-sm text-muted-foreground">{t('unsupported')}</p>
        ) : zombies.total === 0 ? (
          <p className="text-sm text-muted-foreground">{t('zombies.none')}</p>
        ) : (
          <ul className="space-y-2">
            {zombies.parents.map((p) => (
              <li key={p.pid} className="text-sm">
                <p className="break-all">
                  {t('zombies.parent', {
                    name: p.app || p.container || p.name,
                    pid: p.pid,
                    count: p.count,
                  })}
                </p>
                <p className="text-xs break-words text-muted-foreground">
                  {p.advice}
                </p>
              </li>
            ))}
          </ul>
        )}
      </section>
    </>
  )
}

function Folders() {
  const { t } = useTranslation('serverFacts')
  const [draft, setDraft] = useState('/var')
  const [path, setPath] = useState<string | null>(null)
  const scan = useDiskFolders(path)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const next = draft.trim()
    if (!next) return
    if (next === path) void scan.refetch()
    else setPath(next)
  }

  const report = scan.data
  return (
    <section className="space-y-2">
      <h3 className="text-sm font-semibold">{t('folders.title')}</h3>
      <form onSubmit={submit} className="flex flex-wrap items-center gap-2">
        <Input
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          aria-label={t('folders.path')}
          className="h-8 min-w-48 flex-1 font-mono text-sm"
        />
        <Button
          type="submit"
          size="sm"
          variant="outline"
          disabled={!draft.trim() || scan.isFetching}
        >
          {scan.isFetching ? t('folders.scanning') : t('folders.scan')}
        </Button>
      </form>
      {scan.error ? (
        <p role="alert" className="text-sm text-destructive">
          {scan.error.message}
        </p>
      ) : null}
      {report ? (
        <>
          <p className="text-sm break-all">
            {t('folders.total', {
              path: report.path,
              size: formatBytes(report.bytes),
            })}
          </p>
          {report.timed_out || report.depth_capped ? (
            <p className="text-xs text-destructive">{t('folders.partial')}</p>
          ) : null}
          {report.unreadable > 0 ? (
            <p className="text-xs text-muted-foreground">
              {t('folders.unreadable', { count: report.unreadable })}
            </p>
          ) : null}
          <ul className="space-y-1">
            {report.folders.map((f) => (
              <li key={f.path} className="flex justify-between gap-3 text-sm">
                <span className="min-w-0 font-mono break-all">{f.path}</span>
                <span className="shrink-0 tabular-nums">
                  {formatBytes(f.bytes)}
                </span>
              </li>
            ))}
          </ul>
        </>
      ) : null}
    </section>
  )
}

// ref: 6f304c33c1c3
