import { lazy, Suspense, useState } from 'react'
import type { TFunction } from 'i18next'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { STANDALONE_SCOPE } from '../../lib/standaloneDomain'
import {
  useUnusedReport,
  type UnusedDatabase,
} from '../../queries/unusedReport'

const RetireDatabaseDialog = lazy(() =>
  import('./RetireDatabaseDialog').then((m) => ({
    default: m.RetireDatabaseDialog,
  })),
)

// Compact list of unused apps, secrets, domains and databases. Nothing here deletes.
const ROW =
  'flex flex-col gap-0.5 sm:flex-row sm:items-center sm:justify-between sm:gap-3'
// min-h-11 keeps the tap target at 44px; anywhere-wrap stops long names pushing the card wider.
const NAME = 'min-w-0 [overflow-wrap:anywhere] font-medium'
const LINK = `${NAME} flex min-h-11 items-center rounded-sm hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring`
const PLAIN = `${NAME} flex min-h-11 items-center`
const REASON =
  '-mt-2 pb-2 text-muted-foreground sm:m-0 sm:shrink-0 sm:p-0 sm:text-right'

function reasonLabel(t: TFunction<'cleanup'>, reason: string): string {
  switch (reason) {
    case 'app_stopped':
      return t('unused.reason.app_stopped')
    case 'app_deleted':
      return t('unused.reason.app_deleted')
    default:
      return t('unused.reason.no_reference')
  }
}

export function UnusedReportPanel() {
  const { t } = useTranslation('cleanup')
  const report = useUnusedReport()
  const canWrite = useCanWriteSensitive()
  // Held here so the dialog survives the row leaving the reloaded report.
  const [retiring, setRetiring] = useState<UnusedDatabase | null>(null)

  if (report.isPending) return <Skeleton className="h-24 w-full" />

  const data = report.data
  const databases = data?.databases ?? []
  const kept = data?.databases_kept ?? []
  // An unchecked database list must not read as "nothing unused".
  const unchecked = Boolean(data?.databases_note) || data?.databases === null
  const hasRows = (data?.total ?? 0) > 0 || databases.length > 0

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('unused.title')}</CardTitle>
        <p className="text-sm text-muted-foreground">{t('unused.noDelete')}</p>
      </CardHeader>
      <CardContent className="text-sm">
        {report.error || !data ? (
          <p role="alert" className="text-destructive">
            {t('unused.error')}{' '}
            <button
              type="button"
              className="rounded-sm font-medium underline underline-offset-4 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              onClick={() => {
                void report.refetch()
              }}
            >
              {t('retry')}
            </button>
          </p>
        ) : (
          <>
            {unchecked ? (
              <p className="pb-2 text-muted-foreground">
                {data.databases_note || t('unused.databases.unsupported')}
              </p>
            ) : null}
            {!hasRows && !unchecked ? (
              <p className="text-muted-foreground">{t('unused.empty')}</p>
            ) : null}
            {databases.length > 0 && !canWrite ? (
              <p className="pb-2 text-muted-foreground">
                {t('unused.databases.noPermission')}
              </p>
            ) : null}
            <ul className="divide-y divide-border">
              {databases.map((d) => (
                <li key={`db-${d.name}`} className={ROW}>
                  <Link
                    to="/databases/$name"
                    params={{ name: d.name }}
                    className={LINK}
                  >
                    {d.name}
                  </Link>
                  <span className="flex flex-wrap items-center gap-2 pb-2 sm:justify-end sm:pb-0">
                    <span className="text-muted-foreground">{d.why}</span>
                    {canWrite ? (
                      <Button
                        size="sm"
                        variant="outline"
                        aria-label={t('unused.databases.actionFor', {
                          name: d.name,
                        })}
                        onClick={() => {
                          setRetiring(d)
                        }}
                      >
                        {t('unused.databases.action')}
                      </Button>
                    ) : null}
                  </span>
                </li>
              ))}
              {data.apps.map((a) => (
                <li key={`app-${a.name}`} className={ROW}>
                  <Link
                    to="/apps/$name"
                    params={{ name: a.name }}
                    className={LINK}
                  >
                    {a.name}
                  </Link>
                  <span className={REASON}>
                    {t('unused.stopped', { count: a.idle_days })}
                  </span>
                </li>
              ))}
              {data.secrets.map((s) => (
                <li
                  key={`secret-${s.kind}-${s.owner ?? ''}-${s.name}`}
                  className={ROW}
                >
                  <span className={PLAIN}>
                    {s.owner ? `${s.owner}/${s.name}` : s.name}
                  </span>
                  <span className={REASON}>{reasonLabel(t, s.reason)}</span>
                </li>
              ))}
              {data.routes.map((r) => (
                <li key={`route-${r.domain}-${r.app ?? ''}`} className={ROW}>
                  <Link
                    to="/domains/$domain"
                    params={{ domain: r.domain }}
                    search={{ app: r.app ?? STANDALONE_SCOPE }}
                    className={LINK}
                  >
                    {r.domain}
                  </Link>
                  <span className={REASON}>{reasonLabel(t, r.reason)}</span>
                </li>
              ))}
            </ul>
            {kept.length > 0 ? (
              <details className="pt-2">
                <summary className="min-h-11 cursor-pointer content-center rounded-sm text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
                  {t('unused.databases.kept', { count: kept.length })}
                </summary>
                <ul className="divide-y divide-border">
                  {kept.map((k) => (
                    <li key={k.name} className="py-2 [overflow-wrap:anywhere]">
                      <span className="font-medium">{k.name}</span>
                      <span className="block text-muted-foreground">
                        {k.uses.map((u) => u.detail).join('; ')}
                      </span>
                    </li>
                  ))}
                </ul>
              </details>
            ) : null}
          </>
        )}
      </CardContent>
      {retiring ? (
        <Suspense fallback={null}>
          <RetireDatabaseDialog
            database={retiring}
            onClose={() => {
              setRetiring(null)
            }}
          />
        </Suspense>
      ) : null}
    </Card>
  )
}

// ref: a2e108935f94
