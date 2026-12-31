import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useTlsReport, type TlsStatus } from '../../queries/tlsReport'

const BADGE = {
  ok: 'success',
  warn: 'warning',
  fail: 'destructive',
  unknown: 'outline',
} as const satisfies Record<TlsStatus, string>

export function TlsReportCard({
  onOpenHost,
}: {
  onOpenHost: (host: string) => void
}) {
  const { t } = useTranslation('tlsReport')
  const report = useTlsReport()
  const data = report.data
  const attention = data?.domains.filter((d) => d.status !== 'ok').length ?? 0
  return (
    <section
      aria-labelledby="tls-report-title"
      className="rounded-lg border border-border bg-card px-3 py-2"
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h2 id="tls-report-title" className="text-sm font-semibold">
          {t('title')}
        </h2>
        <span role="status">
          {data && data.domains.length > 0 ? (
            <Badge variant={attention > 0 ? 'warning' : 'success'}>
              {attention > 0
                ? t('attention', { count: attention })
                : t('allGood')}
            </Badge>
          ) : null}
        </span>
        <p className="text-xs text-muted-foreground">{t('description')}</p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="ml-auto"
          disabled={report.isFetching}
          onClick={() => {
            void report.refetch()
          }}
        >
          <ShieldCheckGlassIcon size="1.1em" aria-hidden="true" />
          {report.isFetching ? t('checking') : t('run')}
        </Button>
      </div>
      {report.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {report.error.message}
        </p>
      ) : null}
      {data && data.domains.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('empty')}</p>
      ) : null}
      {data && data.skipped > 0 ? (
        <p className="text-xs text-tone-warning">
          {t('skipped', { count: data.skipped })}
        </p>
      ) : null}
      {data && data.domains.length > 0 ? (
        <ul className="mt-1 max-h-72 divide-y divide-border overflow-y-auto text-xs">
          {data.domains.map((d) => (
            <li key={d.domain} className="space-y-1 py-1.5">
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  variant="ghost"
                  size="sm"
                  className="h-auto max-w-full font-mono break-all whitespace-normal"
                  onClick={() => {
                    onOpenHost(d.domain)
                  }}
                >
                  {d.domain}
                </Button>
                <Badge variant={BADGE[d.status]}>
                  {t(`status.${d.status}`)}
                </Badge>
                <span className="text-muted-foreground">
                  {[
                    d.versions.join(', '),
                    d.chain.length > 0
                      ? t('chain', { count: d.chain.length })
                      : '',
                    d.days_left === undefined
                      ? ''
                      : t('daysLeft', { count: d.days_left }),
                  ]
                    .filter(Boolean)
                    .join(' | ')}
                </span>
              </div>
              {d.issues.map((i) => (
                <p key={i.code} className="pl-2 text-muted-foreground">
                  {t(`fix.${i.code}`, { defaultValue: i.fix })}
                </p>
              ))}
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}
