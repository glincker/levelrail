import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { toast } from '@/components/ui/toast'
import { useErrorIssue, useSetErrorStatus } from '../../queries/errorTracking'
import type { ErrorStatus } from '../../types/errorTracking'
import { useErrorIssueLinks, useOpenErrorIssue } from '../../queries/issues'
import { RepoIssueButton } from './RepoIssueButton'
import { SourceMapHint } from './SourceMapHint'
import { StackTrace } from './StackTrace'
import { useSourceLinker } from '../../hooks/useSourceLinker'

const SuspectCommits = lazy(() => import('./SuspectCommits'))

/** ErrorIssueDetail shows an issue's latest event stack and its actions. */
export function ErrorIssueDetail({
  app,
  fingerprint,
}: {
  app: string
  fingerprint: string
}) {
  const { t } = useTranslation('errors')
  const { data, isPending, error } = useErrorIssue(app, fingerprint)
  const setStatus = useSetErrorStatus(app)
  const links = useErrorIssueLinks(app)
  const openIssue = useOpenErrorIssue(app)
  const frameLink = useSourceLinker(app, data?.events[0]?.deploy_id)

  if (isPending) {
    return (
      <p className="text-sm text-muted-foreground">{t('detail.loading')}</p>
    )
  }
  if (error) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          {t('list.loadError', { message: error.message })}
        </AlertDescription>
      </Alert>
    )
  }
  const latest = data.events[0]
  const exceptions = latest?.exceptions ?? []
  const missingMaps = latest?.missing_source_maps ?? []

  function act(status: ErrorStatus) {
    setStatus.mutate(
      { fingerprint, status },
      {
        onSuccess: () => {
          toast.add({ title: t('detail.updated'), type: 'success' })
        },
        onError: (e) => {
          toast.add({
            title: t('detail.updateFailed'),
            description: e.message,
            type: 'error',
          })
        },
      },
    )
  }

  const status = data.issue.status
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        {status !== 'resolved' ? (
          <Button
            type="button"
            size="sm"
            disabled={setStatus.isPending}
            onClick={() => {
              act('resolved')
            }}
          >
            {t('detail.resolve')}
          </Button>
        ) : null}
        {status !== 'ignored' ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={setStatus.isPending}
            onClick={() => {
              act('ignored')
            }}
          >
            {t('detail.ignore')}
          </Button>
        ) : null}
        {status !== 'open' ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={setStatus.isPending}
            onClick={() => {
              act('open')
            }}
          >
            {t('detail.reopen')}
          </Button>
        ) : null}
        <RepoIssueButton
          issue={links.data?.issues?.find((i) => i.ref === fingerprint)}
          pending={openIssue.isPending}
          onOpen={(confirmPublic) =>
            openIssue.mutateAsync({ fingerprint, confirmPublic })
          }
        />
        <span className="text-xs text-muted-foreground">
          {t('detail.samples', { count: data.events.length })}
          {latest?.environment
            ? ` · ${t('detail.environment', { environment: latest.environment })}`
            : ''}
        </span>
      </div>
      <Suspense fallback={<ListSkeleton rows={2} />}>
        <SuspectCommits app={app} fingerprint={fingerprint} />
      </Suspense>
      <h4 className="text-xs font-medium text-muted-foreground">
        {t('detail.stack')}
      </h4>
      {missingMaps.length > 0 ? (
        <SourceMapHint
          app={app}
          release={latest?.release}
          files={missingMaps}
        />
      ) : null}
      <StackTrace exceptions={exceptions} frameLink={frameLink} />
    </div>
  )
}
