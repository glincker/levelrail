import { EmptyState } from '@/components/ui/empty-state'
import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon, ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { useBrand } from '../hooks/useBrand'
import { cliCommand } from '../lib/cliCommand'
import { useResilienceReport } from '../queries/resilience'
import type { ChaosResult } from '../queries/resilience'
import { formatDateTime } from '@/lib/formatDate'
import { Summary } from '@/components/ui/summary'

const STATUS_VARIANT = {
  passed: 'success',
  failed: 'destructive',
  skipped: 'muted',
} as const

function formatMs(ms: number): string {
  return ms > 0 ? `${Math.round(ms)} ms` : '-'
}

function ResultRow({ result }: { result: ChaosResult }) {
  const { t } = useTranslation(['resilience', 'settingsSections'])
  return (
    <li className="space-y-1 px-4 py-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-medium">
          {t(`scenario.${result.scenario}`, { defaultValue: result.scenario })}
        </span>
        <Badge variant={STATUS_VARIANT[result.status]}>
          {t(`status.${result.status}`)}
        </Badge>
      </div>
      <p className="text-sm text-muted-foreground">{result.summary}</p>
      <dl className="flex flex-wrap gap-x-6 gap-y-1 text-xs text-muted-foreground">
        <div className="flex gap-1">
          <dt>{t('metrics.recovery')}</dt>
          <dd className="text-foreground">{formatMs(result.recovery_ms)}</dd>
        </div>
        <div className="flex gap-1">
          <dt>{t('metrics.errors')}</dt>
          <dd className="text-foreground">
            {result.request_errors} / {result.requests}
          </dd>
        </div>
        <div className="flex gap-1">
          <dt>{t('metrics.ranAt')}</dt>
          <dd className="text-foreground">
            {formatDateTime(new Date(result.ran_at))}
          </dd>
        </div>
      </dl>
    </li>
  )
}

/** ResilienceReportCard shows the last recorded chaos result per scenario, read only. */
export function ResilienceReportCard() {
  const { t } = useTranslation(['resilience', 'settingsSections'])
  const brand = useBrand()
  const { data, isLoading, isError, isFetching, refetch } =
    useResilienceReport()

  const failed = data?.latest.filter((r) => r.status === 'failed').length ?? 0
  const summary = data
    ? t('systemPage.sections.resilienceSummary', {
        ns: 'settingsSections',
        passed: data.latest.filter((r) => r.status === 'passed').length,
        total: data.latest.length,
      })
    : t('systemPage.sections.loading', { ns: 'settingsSections' })

  return (
    <SettingsSection
      id="resilience-report"
      icon={<ShieldCheckGlassIcon className="size-5" />}
      title={t('title')}
      description={t('description')}
      summary={summary}
      attention={failed > 0 ? { label: summary } : undefined}
      actions={
        <Button
          variant="outline"
          size="sm"
          onClick={() => void refetch()}
          disabled={isFetching}
        >
          <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
          {t('retry')}
        </Button>
      }
      keywords={t('systemPage.sections.keywords.resilience', {
        ns: 'settingsSections',
      })}
    >
      {isLoading || isError || (data && data.latest.length === 0) ? (
        <div className="space-y-3 p-4">
          {isLoading && <ListSkeleton rows={3} />}
          {isError && (
            <Alert variant="destructive">
              <AlertDescription>{t('loadError')}</AlertDescription>
            </Alert>
          )}
          {data && data.latest.length === 0 && (
            <EmptyState
              kind="first-run"
              icon={
                <ShieldCheckGlassIcon className="size-5" aria-hidden="true" />
              }
              title={t('empty.title')}
              description={t('empty.body')}
            />
          )}
        </div>
      ) : null}
      {data && data.latest.length > 0 && (
        <ul className="divide-y divide-border">
          {data.latest.map((r) => (
            <ResultRow key={r.scenario} result={r} />
          ))}
        </ul>
      )}
      <div className="space-y-3 p-4">
        {data && data.not_yet_measured.length > 0 && (
          <ul className="space-y-1 rounded-(--glinr-radius-element) bg-muted/40 p-3 text-sm text-muted-foreground">
            {data.not_yet_measured.map((name) => (
              <li
                key={name}
                className="flex items-center justify-between gap-2"
              >
                <span>{t(`scenario.${name}`, { defaultValue: name })}</span>
                <Badge variant="muted">{t('notMeasured')}</Badge>
              </li>
            ))}
          </ul>
        )}
        <details className="text-xs text-muted-foreground">
          <Summary>{t('cli.summary')}</Summary>
          <p className="mt-2">
            <code>{cliCommand(brand, 'bench chaos run all --record')}</code>
          </p>
          <p>{t('cli.note')}</p>
        </details>
      </div>
    </SettingsSection>
  )
}
