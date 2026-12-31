import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { InfoGlassIcon, RotateCcwGlassIcon } from '@thesvg/ui-react'
import type { DeployCompare, DeployCompareSide } from '../types/deployCompare'
import type { EnvironmentResource } from '../types/environment'
import { useApp } from '../queries/apps'
import { useTriggerDeploy } from '../queries/deploys'
import { useProtectedEnvironment } from '../queries/environments'
import { formatDeployDuration } from '../lib/deployDuration'
import { DEPLOY_ATTEMPT_SOURCE_LABEL } from '../lib/deployAttemptPresentation'
import type { DeployAttemptSource } from '../types/deployAttempt'
import { ProtectedEnvironmentNotice } from './ProtectedEnvironmentNotice'
import { DeployDiffPanel } from './DeployDiffPanel'
import { DeployCompareCommitsCard } from './DeployCompareCommitsCard'
import { DeployWhatChanged } from './DeployWhatChanged'
import { ApiChangesCard } from './deployChanges/ApiChangesCard'
import { DeployRefLine } from './deploy/DeployRefLine'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'

const VisualCompareCard = lazy(
  () => import('./visualCompare/VisualCompareCard'),
)

// DeployCompareView renders GET .../deploys/compare's before/after diff:
// two side cards (each with its own "Roll back to this" CTA, distinct
// from the deploy history list's own rollback button, per this task's
// own requirement), the fields that actually differ, and an explicit
// note about what deploy_attempts never snapshotted rather than a
// fabricated diff for data that was never captured.
export function DeployCompareView({
  appName,
  compare,
}: {
  appName: string
  compare: DeployCompare
}) {
  const { t } = useTranslation('deploys')
  const { data: app } = useApp(appName)
  const protectedEnv = useProtectedEnvironment(app)
  const [ackProtected, setAckProtected] = useState(false)

  return (
    <div className="space-y-4">
      {protectedEnv?.protected ? (
        <ProtectedEnvironmentNotice
          id="deploy-compare-ack-protected"
          environmentName={protectedEnv.name}
          acknowledged={ackProtected}
          onAcknowledgedChange={setAckProtected}
        />
      ) : null}

      <div className="grid gap-4 sm:grid-cols-2">
        <DeployCompareSideCard
          appName={appName}
          label={t('compareView.from')}
          side={compare.from}
          protectedEnv={protectedEnv}
          ackProtected={ackProtected}
        />
        <DeployCompareSideCard
          appName={appName}
          label={t('compareView.to')}
          side={compare.to}
          protectedEnv={protectedEnv}
          ackProtected={ackProtected}
        />
      </div>

      {compare.from.deploy_id ? (
        <Suspense fallback={null}>
          <VisualCompareCard
            appName={appName}
            from={compare.from.deploy_id}
            to={compare.to.deploy_id}
          />
        </Suspense>
      ) : null}

      <DeployDiffPanel compare={compare} />

      <DeployWhatChanged compare={compare} />

      {compare.from.deploy_id && compare.to.deploy_id ? (
        <ApiChangesCard
          appName={appName}
          from={compare.from.deploy_id}
          to={compare.to.deploy_id}
        />
      ) : null}

      <DeployCompareCommitsCard appName={appName} compare={compare} />

      <Alert>
        <InfoGlassIcon className="size-5 text-tone-info" />
        <AlertDescription>
          <p>{compare.note}</p>
          {compare.unsnapshotted_fields.length > 0 ? (
            <p className="mt-1.5 font-mono text-xs opacity-80">
              {t('compareView.notTracked', {
                fields: compare.unsnapshotted_fields.join(', '),
              })}
            </p>
          ) : null}
        </AlertDescription>
      </Alert>
    </div>
  )
}

function DeployCompareSideCard({
  appName,
  label,
  side,
  protectedEnv,
  ackProtected,
}: {
  appName: string
  label: string
  side: DeployCompareSide
  protectedEnv: EnvironmentResource | undefined
  ackProtected: boolean
}) {
  const { t } = useTranslation('deploys')
  const triggerDeploy = useTriggerDeploy(appName)

  const handleRollback = () => {
    triggerDeploy.mutate(
      { image: side.image, confirm: ackProtected },
      {
        onSuccess: () => {
          toast.add({
            title: t('compareView.rollbackTriggered'),
            description: t('compareView.redeploying', { image: side.image }),
            type: 'success',
          })
        },
      },
    )
  }

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 space-y-0">
        <CardTitle className="text-sm text-muted-foreground">{label}</CardTitle>
        {side.is_current ? (
          <Badge variant="outline">{t('compareView.running')}</Badge>
        ) : side.status ? (
          <Badge variant="outline">{side.status}</Badge>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-2">
        <TruncatedText
          as="p"
          text={side.image}
          className="truncate font-mono text-sm font-medium text-foreground"
        />
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          {side.commit_sha ? (
            <span className="rounded bg-muted px-1.5 py-0.5 font-mono">
              {side.commit_sha.slice(0, 7)}
            </span>
          ) : null}
          {side.source ? (
            <Badge variant="outline" className="shrink-0">
              {DEPLOY_ATTEMPT_SOURCE_LABEL[
                side.source as DeployAttemptSource
              ] ?? side.source}
            </Badge>
          ) : null}
        </div>
        <DeployRefLine appName={appName} deployId={side.deploy_id} />
        {side.started_at ? (
          <p className="text-xs text-muted-foreground/70">
            {t('compareView.started', {
              date: formatDateTime(new Date(side.started_at)),
            })}
            {side.finished_at
              ? ` · ${formatDeployDuration(side.started_at, side.finished_at)}`
              : ''}
          </p>
        ) : null}

        {!side.is_current ? (
          <Button
            variant="outline"
            size="sm"
            className="mt-1"
            onClick={handleRollback}
            disabled={
              triggerDeploy.isPending ||
              (protectedEnv?.protected && !ackProtected)
            }
          >
            <RotateCcwGlassIcon className="size-5" data-icon="inline-start" />
            {triggerDeploy.isPending
              ? t('compareView.rollingBack')
              : t('compareView.rollbackTo')}
          </Button>
        ) : null}
      </CardContent>
    </Card>
  )
}
