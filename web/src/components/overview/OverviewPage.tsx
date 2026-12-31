import { useTranslation } from 'react-i18next'
import {
  Fragment,
  Suspense,
  lazy,
  useEffect,
  useState,
  type ReactNode,
} from 'react'
import {
  CopyGlassIcon,
  ExternalLinkGlassIcon,
  RocketGlassIcon,
  RotateCwGlassIcon,
} from '@thesvg/ui-react'
import { useAppStatus } from '../../queries/appStatus'
import { useGitSource } from '../../queries/gitSources'
import { ApiError } from '../../lib/apiError'
import { useIsStaticSite } from '../../queries/staticSites'
import { DropDeployCard } from '../dropdeploy/DropDeployCard'
import { registerPageActions } from '../../lib/pageActions'
import type { AppDetail } from '../../types/appDetail'
import type { ReconcileCondition } from '../../types/deploy'
import type { DeployAttempt } from '../../types/deployAttempt'
import { DebugCopyButton } from '../debugCopy/DebugCopyButton'
import { DiagnosisCard } from './DiagnosisCard'
import { useDiagnosisShown } from './useDiagnosisShown'
import { RecommendedNextCard } from './RecommendedNextCard'
import { AppHealthScorePanel } from '../AppHealthScorePanel'
import type { DeployTab } from './DeploySheet'
import { LazyDeploySheet } from './LazyDeploySheet'
import { DetailsSection } from './DetailsSection'
import { UploadSourceCard } from './UploadSourceCard'
import { latestUpload } from './uploadSource'
import { LogsTail } from './LogsTail'
import { OverviewHero } from './OverviewHero'
import { OverviewSuggestions } from './OverviewSuggestions'
import { useOverviewSuggestions } from './useOverviewSuggestions'
import { RecommendedSetup } from './RecommendedSetup'
import { useSetupDismissed } from './useSetupDismissed'
import { computeOverviewLayout, type OverviewSection } from './overviewLayout'
import { computeSetup } from './suggestions'
import { AppAccessCard } from '../AppAccessCard'
import { AppAccessDetails } from '../templates/AppAccessDetails'
import { useAppUrls } from '../../queries/appUrls'
import { pickOpenUrl } from '../appAccessRows'
import { useAppTraffic } from '../../queries/appTraffic'
import { useResourceReading } from './useResourceReading'
import { isImageDeploy } from './suggestions'
import { StaticStatStrip } from './StaticStatStrip'
import { RecentDeploys } from './RecentDeploys'
import { DeployActivity } from './DeployActivity'
import { HeroFacts, TrafficRetry } from './HeroFacts'
import { RailLayout } from '../shell/RailLayout'
import { appIsDown } from './heroStatus'
import { isAwaitingReadiness } from '../../lib/appStatus'
import { AppStatusStrip } from './AppStatusStrip'
import { pickFix } from './pickFix'
import { AppWiring } from './AppWiring'
import type { VisitorsWindow } from '../../queries/appVisitors'
import { useAppUrl } from './useAppUrl'
import { useOverviewActions } from './useOverviewActions'
import { useOverviewHotkeys } from './useOverviewHotkeys'
import { OverviewShortcutsHelp } from './OverviewShortcutsHelp'

// Lazy so the preview (and its iframe code) stays out of the route chunk.
const OverviewPreview = lazy(() => import('./OverviewPreview'))
// Below-the-fold cards load on demand to keep the overview chunk inside its budget.
const VisitorsCard = lazy(() =>
  import('./VisitorsCard').then((m) => ({ default: m.VisitorsCard })),
)
const RunningNow = lazy(() => import('./RunningNow'))
const AppRecentPreviews = lazy(() =>
  import('./AppRecentPreviews').then((m) => ({ default: m.AppRecentPreviews })),
)

export function OverviewPage({
  app,
  conditions,
  attempts,
}: {
  app: AppDetail
  conditions: ReconcileCondition[]
  attempts: DeployAttempt[]
}) {
  useTranslation('overviewSuggestions', { useSuspense: false })
  const { t } = useTranslation('appOverview')
  const [deployTab, setDeployTab] = useState<DeployTab | null>(null)
  const [range, setRange] = useState<VisitorsWindow>('24h')
  const baseUrl = useAppUrl(app)
  const { data: urls } = useAppUrls(app.name)
  const openUrl = baseUrl ?? pickOpenUrl(urls)
  const url = openUrl
  const latest = attempts[0]
  const reading = useResourceReading(app)
  const git = useGitSource(app.name)
  const isStatic = useIsStaticSite(app.name)
  const uploadAttempt = git.data ? undefined : latestUpload(attempts)
  const appStatus = useAppStatus(app.name).data
  const rawSuggestions = useOverviewSuggestions(
    app,
    reading,
    latest,
    conditions,
  )
  // Stopped on purpose is not a failure to diagnose.
  const diagnosisShown = useDiagnosisShown(app.name) && !app.suspended
  // The Diagnosis card already states the failure, so its twin suggestions are dropped.
  const awaitingReadiness = isAwaitingReadiness(conditions, appStatus?.outcome)
  const suggestions =
    diagnosisShown || awaitingReadiness
      ? {
          ...rawSuggestions,
          attention: rawSuggestions.attention.filter(
            (d) => d.id !== 'failed_deploy' && d.id !== 'unhealthy',
          ),
        }
      : rawSuggestions
  const setup = useSetupDismissed(app.name)
  const { data: traffic } = useAppTraffic(app.name)
  const setupState = computeSetup({
    app,
    hasGitSource: Boolean(git.data),
    imageDeployed: isImageDeploy(latest?.source),
  })
  const layout = computeOverviewLayout({
    attentionCount: suggestions.attention.length,
    diagnosisShown,
    hasTraffic: Boolean(traffic?.hasTraffic),
    trafficKnown: traffic !== undefined,
    suspended: app.suspended,
    isStatic,
    setupRemaining:
      setupState.items.length - setupState.done + suggestions.setup.length,
    setupDismissed: setup.dismissed,
  })
  const actions = useOverviewActions(app, url)
  const { openApp, copyUrl, restart, redeploy } = actions

  useEffect(
    () =>
      registerPageActions([
        {
          key: 'page-open-app',
          label: `Open ${app.name}`,
          icon: <ExternalLinkGlassIcon size="1.4em" />,
          run: openApp,
          hint: ['O'],
        },
        {
          key: 'page-deploy',
          label: `Deploy ${app.name}...`,
          icon: <RocketGlassIcon size="1.4em" />,
          run: () => setDeployTab('existing-image'),
          hint: ['Shift', 'D'],
        },
        {
          key: 'page-restart',
          label: `Restart ${app.name}`,
          icon: <RotateCwGlassIcon size="1.4em" />,
          run: restart,
        },
        {
          key: 'page-redeploy',
          label: `Redeploy ${app.name}`,
          icon: <RocketGlassIcon size="1.4em" />,
          run: redeploy,
        },
        {
          key: 'page-copy-url',
          label: `Copy URL of ${app.name}`,
          icon: <CopyGlassIcon size="1.4em" />,
          run: copyUrl,
          hint: ['C'],
        },
      ]),
    [app.name, openApp, copyUrl, restart, redeploy],
  )
  useOverviewHotkeys({
    onOpenApp: openApp,
    onCopyUrl: copyUrl,
    onDeploy: () => setDeployTab('existing-image'),
  })

  const serverOutcome = appStatus?.outcome
    ? { outcome: appStatus.outcome, reason: appStatus.outcome_reason }
    : undefined
  const sections: Record<OverviewSection, ReactNode> = {
    attention: (
      <OverviewSuggestions
        app={app}
        descriptors={suggestions.attention}
        dismiss={suggestions.dismiss}
        latest={latest}
        anchorId="overview-attention"
      />
    ),
    access: (
      <div className="space-y-4">
        <AppAccessCard appName={app.name} />
        <AppAccessDetails app={app} />
      </div>
    ),
    kpis:
      layout.traffic === 'hidden' ? null : (
        <Suspense fallback={null}>
          <VisitorsCard
            appName={app.name}
            window={isStatic ? range : undefined}
            onWindowChange={isStatic ? setRange : undefined}
          />
        </Suspense>
      ),
    diagnosis: app.suspended ? null : (
      <DiagnosisCard
        appName={app.name}
        awaitingReadiness={awaitingReadiness}
        latest={latest}
        debugAction={
          <DebugCopyButton
            appName={app.name}
            deployId={latest?.status === 'failed' ? latest.id : undefined}
          />
        }
      />
    ),
    health: <AppHealthScorePanel appName={app.name} />,
    activity: (
      <div className="space-y-3">
        {isStatic ? <DropDeployCard appName={app.name} /> : null}
        {uploadAttempt && !isStatic ? (
          <DropDeployCard appName={app.name} source />
        ) : null}
        {uploadAttempt && !isStatic ? (
          <UploadSourceCard
            appName={app.name}
            attempt={uploadAttempt}
            isStatic={isStatic}
          />
        ) : null}
        <DeployActivity
          app={app}
          attempts={attempts}
          conditions={conditions}
          appDown={appIsDown(conditions, serverOutcome)}
          activityOnly={isStatic}
          onDeploy={() => setDeployTab('existing-image')}
        />
        {isStatic ? <LogsTail appName={app.name} /> : null}
      </div>
    ),
    setup: (
      <RecommendedSetup
        app={app}
        hasGitSource={Boolean(git.data)}
        imageDeployed={isImageDeploy(latest?.source)}
        descriptors={suggestions.setup}
        dismissSuggestion={suggestions.dismiss}
        latest={latest}
        onHide={setup.dismiss}
      />
    ),
    details: (
      <DetailsSection app={app} conditions={conditions} isStatic={isStatic} />
    ),
  }
  const preview = (
    <Suspense
      fallback={<div className="aspect-[8/5] w-full rounded-md bg-muted" />}
    >
      <OverviewPreview
        appName={app.name}
        attempts={attempts}
        url={openUrl}
        isStatic={isStatic}
        onDeploy={setDeployTab}
      />
    </Suspense>
  )
  const shows = (id: OverviewSection) => layout.sections.includes(id)
  const top = layout.sections.filter(
    (id) => id === 'attention' || id === 'diagnosis',
  )
  const hero = (
    <OverviewHero
      app={app}
      conditions={conditions}
      latestAttempt={latest}
      attempts={attempts}
      url={openUrl}
      attentionCount={suggestions.attention.length}
      serverOutcome={serverOutcome}
      onDeploy={setDeployTab}
      gitMissing={git.error instanceof ApiError && git.error.status === 404}
      isStatic={isStatic}
      statStrip={
        isStatic ? (
          <StaticStatStrip appName={app.name} range={range} latest={latest} />
        ) : undefined
      }
      domainCount={app.domains?.length ?? 0}
      recent={
        isStatic ? (
          <RecentDeploys appName={app.name} attempts={attempts} />
        ) : undefined
      }
      preview={isStatic ? preview : undefined}
      facts={
        isStatic ? undefined : (
          <HeroFacts
            app={app}
            latest={latest}
            reading={reading}
            showResources={layout.containerMetrics}
            showRequests={layout.traffic !== 'hidden'}
          />
        )
      }
      summary={
        isStatic ? undefined : (
          <div className="space-y-3">
            <AppStatusStrip
              app={app}
              attempts={attempts}
              url={openUrl}
              attentionCount={suggestions.attention.length}
              fix={pickFix({
                conditions,
                suspended: app.suspended,
                latest,
                serverOutcome: appStatus?.outcome,
              })}
            />
            {app.suspended ? null : (
              <Suspense fallback={null}>
                <RunningNow app={app} attempts={attempts} />
              </Suspense>
            )}
            {layout.traffic !== 'hidden' ? (
              <TrafficRetry app={app.name} />
            ) : null}
          </div>
        )
      }
    />
  )
  const next = (
    <RecommendedNextCard
      app={app}
      latest={latest}
      omit={[
        'add_domain',
        'add_health_check',
        ...(diagnosisShown ? (['failed_deploy'] as const) : []),
        // A static site has no process to probe.
        ...(isStatic ? (['add_health_check'] as const) : []),
      ]}
    />
  )
  const sheet = (
    <LazyDeploySheet
      appName={app.name}
      tab={deployTab}
      onClose={() => setDeployTab(null)}
    />
  )
  if (isStatic) {
    return (
      <div className="space-y-4">
        {actions.confirmDialog}
        {hero}
        {next}
        {layout.sections.map((id) => (
          <Fragment key={id}>{sections[id]}</Fragment>
        ))}
        <OverviewShortcutsHelp />
        {sheet}
      </div>
    )
  }
  const rail = (
    <>
      {preview}
      {sections.access}
      {sections.health}
      {shows('setup') ? sections.setup : null}
      <Suspense fallback={null}>
        <AppRecentPreviews name={app.name} />
      </Suspense>
    </>
  )
  // The overview skips PageTemplate, so it declares the container RailLayout measures.
  return (
    <div className="@container/page space-y-4">
      {actions.confirmDialog}
      {hero}
      <RailLayout rail={rail} railLabel={t('railLabel')}>
        {next}
        {top.map((id) => (
          <Fragment key={id}>{sections[id]}</Fragment>
        ))}
        <AppWiring
          app={app}
          conditions={conditions}
          latest={latest}
          serverOutcome={serverOutcome}
        />
        {sections.activity}
        {sections.kpis}
        <LogsTail appName={app.name} />
        {sections.details}
        <OverviewShortcutsHelp />
      </RailLayout>
      {sheet}
    </div>
  )
}
