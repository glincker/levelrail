import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { usePipelineTest } from '../queries/pipelineTests'
import { MuteTestButton } from './PipelineTestMutes'

export function PipelineTestDetailPanel({
  appName,
  pipelineName,
  testId,
  gitRef,
  muteMaxDays,
  onClose,
}: {
  appName: string
  pipelineName: string
  testId: number
  gitRef?: string
  muteMaxDays?: number
  onClose: () => void
}) {
  const { t, i18n } = useTranslation('pipelines')
  const query = usePipelineTest(appName, pipelineName, testId, gitRef)
  const detail = query.data

  return (
    <section
      aria-label={t('testHistory.detail')}
      className="space-y-3 rounded-lg border border-border p-4 text-sm"
    >
      <div className="flex items-start justify-between gap-3">
        <h3 className="min-w-0 font-semibold break-words text-foreground">
          {detail
            ? [detail.test.class, detail.test.name].filter(Boolean).join(' ')
            : t('testHistory.detail')}
        </h3>
        <Button variant="outline" size="sm" onClick={onClose}>
          {t('testHistory.close')}
        </Button>
      </div>
      {query.error ? (
        <Alert variant="destructive">
          <AlertDescription>{query.error.message}</AlertDescription>
        </Alert>
      ) : !detail ? (
        <Skeleton className="h-24 w-full" />
      ) : (
        <>
          <p className="text-xs break-words text-muted-foreground">
            {[detail.test.job, detail.test.suite].filter(Boolean).join(' / ')}
          </p>
          {detail.test.flaky_reason ? (
            <p className="break-words">{detail.test.flaky_reason}</p>
          ) : null}
          {detail.test.mute ? (
            <p className="break-words">
              {t('testMute.current', {
                until: new Date(detail.test.mute.expires_at).toLocaleString(
                  i18n.language,
                ),
                reason: detail.test.mute.reason,
              })}
            </p>
          ) : muteMaxDays ? (
            <MuteTestButton
              appName={appName}
              pipelineName={pipelineName}
              testId={testId}
              testName={[detail.test.class, detail.test.name]
                .filter(Boolean)
                .join(' ')}
              maxDays={muteMaxDays}
            />
          ) : null}
          {detail.test.newly_failing && detail.test.last_pass_run_number ? (
            <p>
              {t('testHistory.lastPass', {
                run: detail.test.last_pass_run_number,
                sha: (detail.test.last_pass_commit_sha ?? '').slice(0, 12),
              })}
            </p>
          ) : null}
          {detail.truncated ? (
            <p className="text-xs text-muted-foreground">
              {t('testHistory.truncated')}
            </p>
          ) : null}
          {detail.total > detail.results.length ? (
            <p className="text-xs text-muted-foreground">
              {t('testHistory.newestResults', {
                shown: detail.results.length,
                total: detail.total,
              })}
            </p>
          ) : null}
          <ul className="max-h-96 divide-y divide-border overflow-auto">
            {detail.results.map((r) => (
              <li
                key={r.run_id}
                className="flex flex-wrap items-center justify-between gap-2 py-1.5"
              >
                <Link
                  to="/apps/$name/pipelines/runs/$runId"
                  params={{ name: appName, runId: r.run_id }}
                  className="underline underline-offset-2"
                >
                  #{r.run_number}
                </Link>
                <span>
                  {t(`testHistory.status.${r.status}`, {
                    defaultValue: r.status,
                  })}
                  {r.mixed ? ` (${t('testHistory.mixed')})` : ''}
                </span>
                <span className="text-xs break-all text-muted-foreground">
                  {r.ref} {r.commit_sha.slice(0, 12)}
                </span>
                <span className="text-xs text-muted-foreground">
                  {t('testHistory.ms', { value: r.duration_ms })},{' '}
                  {new Date(r.at).toLocaleString(i18n.language)}
                </span>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  )
}

// ref: b686f8aa3039
