import { lazy, Suspense, useState } from 'react'
import { RunSection } from '../buildStages/RunSection'
import { StageLogPanel } from '../buildStages/StageLogPanel'
import { StageOverview } from '../buildStages/StageOverview'
import { SupplyChainSection } from '../SupplyChainSection'
import type { BuildStageName } from '../../lib/buildStages'
import type { LogLine } from '../../hooks/useLogStream'
import type { DeployState } from '../../lib/deployState'
import type { ReconcileCondition } from '../../types/deploy'
import type { DeployAttempt } from '../../types/deployAttempt'
import type { GitSourceResource } from '../../types/gitSource'
import type { ProbeAttempt } from '../../types/probeAttempt'
import { BuildTab } from './BuildTab'
import { DeployProvenanceLine } from './DeployProvenanceLine'
import { RolloutTab } from './RolloutTab'
import type { TimelineRow } from './timelineRows'
import { useDeployDetailT } from './useDeployDetailT'

// Lazy so the report table stays out of the deploy chunk until it is opened.
const BuildReportSection = lazy(() =>
  import('./BuildReportSection').then((m) => ({
    default: m.BuildReportSection,
  })),
)

const DeployStatementsSection = lazy(() =>
  import('./DeployStatementsSection').then((m) => ({
    default: m.DeployStatementsSection,
  })),
)

/** Reference material about a deploy, closed until asked for. */
export function DeployMoreSections({
  appName,
  deployId,
  attempt,
  gitSource,
  lines,
  noBuildStep,
  finished,
  hasBuildStages,
  rows,
  state,
  nowMs,
  conditions,
  probeAttempts,
}: {
  appName: string
  deployId: string
  attempt: DeployAttempt
  gitSource?: GitSourceResource
  lines: LogLine[]
  noBuildStep: boolean
  finished: boolean
  hasBuildStages: boolean
  rows: TimelineRow[]
  state: DeployState
  nowMs: number
  conditions: ReconcileCondition[]
  probeAttempts?: ProbeAttempt[]
}) {
  const { t } = useDeployDetailT()
  const [stage, setStage] = useState<BuildStageName | null>(null)
  return (
    <div className="space-y-2">
      {hasBuildStages ? (
        <RunSection
          id="waterfall"
          title={t('sections.waterfall')}
          defaultOpen={false}
        >
          <StageOverview
            appName={appName}
            deployId={deployId}
            selected={stage}
            onSelect={setStage}
          />
          {stage ? (
            <StageLogPanel
              key={stage}
              appName={appName}
              deployId={deployId}
              stage={stage}
              finished={finished}
            />
          ) : null}
        </RunSection>
      ) : null}

      <RunSection
        id="summary"
        title={t('sections.summary')}
        chip={attempt.commit_sha?.slice(0, 7)}
        defaultOpen={false}
      >
        <DeployProvenanceLine appName={appName} deployId={deployId} />
        <BuildTab
          part="summary"
          appName={appName}
          deployId={deployId}
          attempt={attempt}
          gitSource={gitSource}
          lines={lines}
          noBuildStep={noBuildStep}
          finished={finished}
          isPaused={false}
          pause={() => undefined}
          resume={() => undefined}
        />
        {finished && !noBuildStep ? (
          <Suspense fallback={null}>
            <BuildReportSection appName={appName} deployId={deployId} />
          </Suspense>
        ) : null}
        <SupplyChainSection
          appName={appName}
          deploymentId={deployId}
          sbomPackages={attempt.sbom_packages}
        />
      </RunSection>

      <RunSection
        id="statements"
        title={t('sections.statements')}
        defaultOpen={false}
      >
        <Suspense fallback={null}>
          <DeployStatementsSection appName={appName} deployId={deployId} />
        </Suspense>
      </RunSection>

      <RunSection
        id="rollout"
        title={t('sections.rollout')}
        defaultOpen={false}
      >
        <RolloutTab
          appName={appName}
          deployId={deployId}
          rows={rows}
          state={state}
          nowMs={nowMs}
          conditions={conditions}
          probeAttempts={probeAttempts}
        />
      </RunSection>
    </div>
  )
}

// ref: 6a5b0cef3502
