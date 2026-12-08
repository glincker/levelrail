import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LoaderGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'
import { SectionCard } from '@/components/ui/section-card'
import { Skeleton } from '@/components/ui/skeleton'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { useBadRelease } from '../../queries/badRelease'
import type {
  BadReleaseReport,
  BadReleaseStatus,
  JudgedRelease,
} from '../../types/badRelease'
import { ReleaseRollback } from './ReleaseRollback'
import { releaseLabel } from '../../lib/releaseLabel'
import { ReleaseStrip } from './ReleaseStrip'

const STATUS_VARIANT = {
  found: 'danger',
  recovered: 'warning',
  none_worse: 'info',
  not_enough_data: 'warning',
} as const satisfies Record<BadReleaseStatus, string>

function Signals({ release }: { release: JudgedRelease }) {
  const { t } = useTranslation('badRelease')
  const s = release.signals
  const none = t('signal.noData')
  const chips = [
    {
      key: 'restarts',
      value: s.restarts
        ? t('signal.perHour', { value: s.restarts.per_hour.toFixed(2) })
        : none,
    },
    {
      key: 'errorGroups',
      value: s.new_error_groups
        ? t('signal.perHour', {
            value: s.new_error_groups.per_hour.toFixed(2),
          })
        : none,
    },
    {
      key: 'errorRate',
      value: s.traffic
        ? `${(s.traffic.error_rate_5xx * 100).toFixed(2)}%`
        : none,
    },
    {
      key: 'p95',
      value: s.traffic
        ? t('signal.ms', { value: Math.round(s.traffic.p95_ms) })
        : none,
    },
    { key: 'failedDeploys', value: String(s.failed_deploys) },
  ] as const
  return (
    <dl className="flex flex-wrap gap-1.5">
      {chips.map((c) => (
        <div key={c.key} className="rounded-md border px-2 py-1">
          <dt className="text-xs text-muted-foreground">
            {t(`signal.${c.key}`)}
          </dt>
          <dd className="text-sm tabular-nums">{c.value}</dd>
        </div>
      ))}
    </dl>
  )
}

function Result({ name, report }: { name: string; report: BadReleaseReport }) {
  const { t } = useTranslation('badRelease')
  const [picked, setPicked] = useState<string | null>(null)
  const releases = report.releases
  const selected =
    releases.find((r) => r.deploy_id === picked) ??
    releases.find((r) => r.deploy_id === report.first_bad_deploy_id) ??
    releases[releases.length - 1]
  const candidate =
    report.status === 'found' ? report.rollback_candidate : undefined
  const notes = report.notes ?? []

  return (
    <div className="space-y-3">
      <Alert variant={STATUS_VARIANT[report.status]}>
        <AlertTitle>{t(`status.${report.status}`)}</AlertTitle>
        {candidate ? (
          <AlertDescription>
            <ReleaseRollback name={name} candidate={candidate} />
          </AlertDescription>
        ) : null}
      </Alert>
      {selected ? (
        <>
          <ReleaseStrip
            releases={releases}
            firstBadId={report.first_bad_deploy_id}
            selectedId={selected.deploy_id}
            onSelect={setPicked}
          />
          <section
            aria-label={t('details', { release: releaseLabel(selected) })}
            aria-live="polite"
            className="space-y-2 border-t pt-2"
          >
            <div className="flex flex-wrap items-center gap-1.5">
              <h3 className="font-mono text-sm">{releaseLabel(selected)}</h3>
              <Badge
                variant={
                  selected.verdict === 'good'
                    ? 'success'
                    : selected.verdict === 'worse'
                      ? 'destructive'
                      : 'muted'
                }
              >
                {t(`verdict.${selected.verdict}`)}
              </Badge>
              {selected.signals.crash_loop ? (
                <Badge variant="destructive">{t('signal.crashLoop')}</Badge>
              ) : null}
              {selected.signals.oom_killed ? (
                <Badge variant="destructive">{t('signal.oom')}</Badge>
              ) : null}
            </div>
            <ul className="list-disc pl-5 text-sm">
              {(selected.why ?? []).map((why) => (
                <li key={why}>{why}</li>
              ))}
            </ul>
            <Signals release={selected} />
          </section>
        </>
      ) : null}
      {notes.length > 0 ? (
        <InlineDisclosure summary={t('notes', { count: notes.length })}>
          <ul className="list-disc pl-5 text-xs text-muted-foreground">
            {notes.map((note) => (
              <li key={note}>{note}</li>
            ))}
          </ul>
        </InlineDisclosure>
      ) : null}
    </div>
  )
}

/** On-demand comparison of recent releases that names the first clearly worse one. */
export function BadReleaseCard({ name }: { name: string }) {
  const { t } = useTranslation('badRelease')
  const { data, error, isFetching, refetch } = useBadRelease(name)
  const checked = data !== undefined || error !== null

  return (
    <SectionCard
      title={t('title')}
      actions={
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={isFetching}
          onClick={() => {
            void refetch()
          }}
        >
          {isFetching ? (
            <LoaderGlassIcon
              size="1.4em"
              aria-hidden="true"
              className="animate-spin motion-reduce:animate-none"
            />
          ) : null}
          {t(checked ? 'again' : 'find')}
        </Button>
      }
    >
      {isFetching ? (
        <div role="status" aria-label={t('comparing')}>
          <Skeleton className="h-16 w-full" />
        </div>
      ) : error ? (
        <ApiErrorAlert error={error} />
      ) : data ? (
        <Result name={name} report={data} />
      ) : null}
    </SectionCard>
  )
}

// ref: 981b43a82eb2
