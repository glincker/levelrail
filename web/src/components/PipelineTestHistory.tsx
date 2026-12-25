import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Skeleton } from '@/components/ui/skeleton'
import {
  TEST_PAGE_SIZE,
  type PipelineTestsSearch,
} from '../lib/pipelineTestsSearch'
import { usePipelineTests } from '../queries/pipelineTests'
import { PipelineTestDetailPanel } from './PipelineTestDetailPanel'
import { PipelineTestMuteList } from './PipelineTestMutes'

const TEXT_FILTERS = ['q', 'job', 'ref'] as const

export function PipelineTestHistory({
  appName,
  pipelineName,
  search,
  onSearch,
}: {
  appName: string
  pipelineName: string
  search: PipelineTestsSearch
  onSearch: (next: PipelineTestsSearch) => void
}) {
  const { t } = useTranslation('pipelines')
  const query = usePipelineTests(appName, pipelineName, search)
  const page = query.data
  const offset = search.offset ?? 0
  const kind = search.filter ?? 'all'
  // Changing a filter returns to the first page and closes the detail.
  const refine = (patch: PipelineTestsSearch) =>
    onSearch({ ...search, ...patch, offset: undefined, test: undefined })

  return (
    <section className="space-y-4">
      <div>
        <h2 className="text-sm font-semibold break-words text-foreground">
          {t('testHistory.title', { name: pipelineName })}
        </h2>
        <p className="mt-1 text-xs text-muted-foreground">
          <Link
            to="/apps/$name/pipelines/$pipeline"
            params={{ name: appName, pipeline: pipelineName }}
            className="underline underline-offset-2"
          >
            {t('testHistory.back')}
          </Link>
          {page?.latest_run
            ? ` ${t('testHistory.latestRun', { run: page.latest_run.number })}`
            : ''}
        </p>
      </div>
      <div className="flex flex-wrap items-end gap-3">
        <SegmentedControl
          aria-label={t('testHistory.list')}
          value={kind}
          onValueChange={(v) => refine({ filter: v === 'all' ? undefined : v })}
          options={[
            { value: 'all', label: t('testHistory.all') },
            { value: 'flaky', label: t('testHistory.flaky') },
            { value: 'new_failures', label: t('testHistory.newFailures') },
          ]}
        />
        {TEXT_FILTERS.map((key) => (
          <div key={key} className="space-y-1">
            <Label htmlFor={`tests-${key}`}>{t(`testHistory.${key}`)}</Label>
            <Input
              id={`tests-${key}`}
              value={search[key] ?? ''}
              onChange={(e) => refine({ [key]: e.target.value || undefined })}
              className="w-44"
            />
          </div>
        ))}
      </div>
      <PipelineTestMuteList
        appName={appName}
        pipelineName={pipelineName}
        mutes={page?.mutes ?? []}
      />
      {search.test ? (
        <PipelineTestDetailPanel
          appName={appName}
          pipelineName={pipelineName}
          testId={search.test}
          gitRef={search.ref}
          muteMaxDays={page?.mute_max_days}
          onClose={() => onSearch({ ...search, test: undefined })}
        />
      ) : null}
      {page?.truncated ? (
        <p className="text-xs text-muted-foreground">
          {t('testHistory.truncated')}
        </p>
      ) : null}
      {query.error ? (
        <Alert variant="destructive">
          <AlertDescription>{query.error.message}</AlertDescription>
        </Alert>
      ) : !page ? (
        <Skeleton className="h-48 w-full" />
      ) : page.tests.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('testHistory.empty')}
        </p>
      ) : (
        <>
          <ul className="divide-y divide-border rounded-lg border border-border text-sm">
            {page.tests.map((test) => (
              <li
                key={test.id}
                className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
              >
                <button
                  type="button"
                  onClick={() => onSearch({ ...search, test: test.id })}
                  className="min-w-0 cursor-pointer text-left break-words text-foreground underline-offset-2 hover:underline"
                >
                  {[test.class, test.name].filter(Boolean).join(' ')}
                  <span className="block text-xs text-muted-foreground">
                    {[test.job, test.suite].filter(Boolean).join(' / ')}
                  </span>
                </button>
                <span className="flex flex-wrap items-center gap-2">
                  {test.newly_failing ? (
                    <Badge variant="destructive">
                      {t('testHistory.newBadge')}
                    </Badge>
                  ) : null}
                  {test.mute ? (
                    <Badge variant="muted">{t('testMute.badge')}</Badge>
                  ) : null}
                  {test.flaky ? (
                    <Badge variant="outline">{t('testHistory.flaky')}</Badge>
                  ) : null}
                  <span className="text-xs text-muted-foreground">
                    {t('testHistory.counts', {
                      passed: test.passed,
                      failed: test.failed,
                      skipped: test.skipped,
                    })}
                    , {t('testHistory.ms', { value: test.avg_duration_ms })}
                  </span>
                </span>
              </li>
            ))}
          </ul>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs text-muted-foreground">
              {t('testHistory.range', {
                from: page.offset + 1,
                to: page.offset + page.tests.length,
                total: page.total,
              })}
            </p>
            <span className="flex gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={offset === 0}
                onClick={() =>
                  onSearch({
                    ...search,
                    offset: Math.max(offset - TEST_PAGE_SIZE, 0) || undefined,
                  })
                }
              >
                {t('testHistory.previous')}
              </Button>
              <Button
                variant="outline"
                size="sm"
                disabled={offset + page.tests.length >= page.total}
                onClick={() =>
                  onSearch({ ...search, offset: offset + TEST_PAGE_SIZE })
                }
              >
                {t('testHistory.next')}
              </Button>
            </span>
          </div>
        </>
      )}
    </section>
  )
}

// ref: c385251ccc7b
