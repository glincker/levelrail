import { BuildQueueBanner } from '../../buildQueue/BuildQueueBanner'
import { lazy, Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { SettingsGlassIcon } from '@thesvg/ui-react'
import { useDeployProgress } from '../../../hooks/useDeployProgress'
import { useApp } from '../../../queries/apps'
import { useAppTimeline } from '../../../queries/appTimeline'
import { useConfigRevisions } from '../../../queries/appConfigRevisions'
import { AppHistoryTimeline } from '../../deployTimeline/AppHistoryTimeline'
import { AppTimeTravel } from '../../deployTimeline/AppTimeTravel'
import { DeployAttemptsList } from '../../DeployAttemptsList'
import { DeploysBelowFold } from './DeploysBelowFold'
import { Card, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import type { DeployTab } from '../../overview/DeploySheet'
import { LazyDeploySheet } from '../../overview/LazyDeploySheet'
import { PendingChangesNotice } from '../PendingChangesNotice'
import { LoadError } from '../../LoadError'
import { isHiddenError } from '../../../lib/attentionIncomplete'

const DeployCandidateCard = lazy(() =>
  import('../../deployCandidate/DeployCandidateCard').then((m) => ({
    default: m.DeployCandidateCard,
  })),
)

export function DeploysTab({ name }: { name: string }) {
  const { t } = useTranslation('common')
  const { attempts, conditions } = useDeployProgress(name)
  const [tab, setTab] = useState<DeployTab | null>(null)

  const { data: app } = useApp(name)
  const timeline = useAppTimeline(name)
  const history = useConfigRevisions(name)
  const activity = timeline.data
  const revisions = history.data
  const loadError = [timeline.error, history.error].find(
    (e) => e !== null && e !== undefined && !isHiddenError(e),
  )

  return (
    <div className="space-y-6">
      <BuildQueueBanner />
      <PendingChangesNotice appName={name} />
      <Suspense fallback={null}>
        <DeployCandidateCard appName={name} />
      </Suspense>
      {loadError ? (
        <LoadError
          error={loadError}
          onRetry={() => {
            void timeline.refetch()
            void history.refetch()
          }}
        />
      ) : null}
      <AppHistoryTimeline
        appName={name}
        attempts={attempts}
        activity={activity ?? []}
        managedByStack={app.managed_by_stack}
        revisions={revisions ?? []}
      />
      <AppTimeTravel
        appName={name}
        attempts={attempts}
        revisions={revisions ?? []}
      />
      <DeployAttemptsList
        appName={name}
        attempts={attempts}
        conditions={conditions}
        onDeploy={() => {
          setTab('existing-image')
        }}
      />
      <DeploysBelowFold appName={name} />
      <Card>
        <CardContent className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <p className="text-sm font-medium text-foreground">
              {t('deployHistory.settingsLink')}
            </p>
            <p className="text-xs text-muted-foreground">
              {t('deployHistory.settingsLinkHint')}
            </p>
          </div>
          <Button
            variant="outline"
            size="sm"
            nativeButton={false}
            render={<Link to="/apps/$name/deploy-settings" params={{ name }} />}
          >
            <SettingsGlassIcon className="size-5" data-icon="inline-start" />
            {t('deployHistory.settingsLinkCta')}
          </Button>
        </CardContent>
      </Card>
      <LazyDeploySheet
        appName={name}
        tab={tab}
        onClose={() => {
          setTab(null)
        }}
      />
    </div>
  )
}

// ref: 17c58838d421
