import { DownloadGlassIcon } from '@thesvg/ui-react'
import { useMemo, useState } from 'react'
import { buttonVariants } from '@/components/ui/button'
import { SectionTitle } from '@/components/ui/typography'
import { cn } from '@/lib/utils'
import type { LogLine } from '../../../hooks/useLogStream'
import {
  BUILD_STAGE_ORDER,
  type BuildStageName,
} from '../../../lib/buildStages'
import {
  formatStepDuration,
  isTraceLine,
  stageLogLines,
  type DeployRail,
  type RailStage,
} from '../../../lib/deployRail'
import { deployLogDownloadURL } from '../../../queries/deployLogs'
import type { DeployAttempt } from '../../../types/deployAttempt'
import type { GitSourceResource } from '../../../types/gitSource'
import { StageLogPanel } from '../../buildStages/StageLogPanel'
import { LogTerminal } from '../../LogTerminal'
import { BuildTab } from '../BuildTab'
import { DeployLogShare } from '../DeployLogShare'
import { useDeployDetailT } from '../useDeployDetailT'
import { RAIL_PANEL_ID, railTabId, type RailSelection } from './railIds'
import { StepLines } from './StepLines'
import { deployLogLineURL, parseLineHash } from '../../../lib/logPermalink'

export interface StagePaneProps {
  appName: string
  deployId: string
  attempt: DeployAttempt
  gitSource?: GitSourceResource
  rail: DeployRail
  selected: RailSelection
  lines: LogLine[]
  showService: boolean
  noBuildStep: boolean
  finished: boolean
  isPaused: boolean
  pause: () => void
  resume: () => void
  /** Live or polling note for the log stream. */
  streamStatus: React.ReactNode
}

function heightFor(count: number): string {
  return count <= 14 ? 'h-72' : 'h-[55dvh] min-h-72 max-h-[40rem]'
}

function LogTools({
  appName,
  deployId,
  streamStatus,
}: {
  appName: string
  deployId: string
  streamStatus: React.ReactNode
}) {
  const { t } = useDeployDetailT()
  return (
    <div className="flex flex-wrap items-center gap-2">
      {streamStatus}
      <DeployLogShare appName={appName} deployId={deployId} />
      <a
        href={deployLogDownloadURL(appName, deployId)}
        download
        className={buttonVariants({ variant: 'outline', size: 'sm' })}
      >
        <DownloadGlassIcon className="size-5" aria-hidden="true" />
        {t('build.download')}
      </a>
    </div>
  )
}

function BuildPane(props: StagePaneProps & { stage: RailStage }) {
  const { t } = useDeployDetailT()
  const { stage } = props
  const [only, setOnly] = useState<BuildStageName | null>(null)
  const names = BUILD_STAGE_ORDER.filter((n) =>
    stage.events.some((e) => e.step === `build:${n}`),
  )
  const output = useMemo(
    () => props.lines.filter((l) => !isTraceLine(l.line)),
    [props.lines],
  )
  const chip = (value: BuildStageName | null, label: string) => (
    <button
      key={label}
      type="button"
      aria-pressed={only === value}
      onClick={() => {
        setOnly(value)
      }}
      className={cn(
        'rounded-full px-3 py-1 text-xs font-medium focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
        only === value
          ? 'bg-primary text-primary-foreground'
          : 'bg-muted text-muted-foreground hover:text-foreground',
      )}
    >
      {label}
    </button>
  )
  return (
    <>
      {names.length > 0 ? (
        <div
          role="group"
          aria-label={t('run.stageFilter')}
          className="flex flex-wrap gap-1"
        >
          {chip(null, t('run.allStages'))}
          {names.map((n) => chip(n, t(`buildStages.stage.${n}`)))}
        </div>
      ) : null}
      {only ? (
        <StageLogPanel
          key={only}
          appName={props.appName}
          deployId={props.deployId}
          stage={only}
          finished={props.finished}
        />
      ) : (
        <BuildTab
          part="logs"
          appName={props.appName}
          deployId={props.deployId}
          attempt={props.attempt}
          gitSource={props.gitSource}
          lines={output}
          noBuildStep={props.noBuildStep}
          finished={props.finished}
          isPaused={props.isPaused}
          pause={props.pause}
          resume={props.resume}
        />
      )}
    </>
  )
}

function Terminal({
  lines,
  height,
  empty,
  linkable = false,
  ...props
}: StagePaneProps & { height: string; empty: string; linkable?: boolean }) {
  // Only the whole log holds every line number a link can point at.
  const [linkedRange] = useState(() =>
    linkable ? parseLineHash(window.location.hash) : null,
  )
  return (
    <LogTerminal
      lines={lines}
      isPaused={props.isPaused}
      pause={props.pause}
      resume={props.resume}
      heightClassName={height}
      isFinished={props.finished}
      emptyStateMessage={empty}
      emptyStatePulse={!props.finished}
      foldSteps
      lineLink={(range) =>
        deployLogLineURL(props.appName, props.deployId, range)
      }
      linkedRange={linkedRange}
      urlFilter
    />
  )
}

/** Right side of the deploy page: one stage's steps and log, or the whole log. */
export function StagePane(props: StagePaneProps) {
  const { t } = useDeployDetailT()
  const { rail, selected, lines } = props
  const stage = rail.stages.find((s) => s.id === selected)
  const own = useMemo(
    () => (stage ? stageLogLines(lines, stage.id, rail) : lines),
    [lines, stage, rail],
  )
  const hasStages = rail.stages.length > 0

  return (
    <div
      id={RAIL_PANEL_ID}
      role={hasStages ? 'tabpanel' : undefined}
      aria-labelledby={hasStages ? railTabId(selected) : undefined}
      tabIndex={-1}
      className="min-w-0 flex-1 space-y-3 p-3 outline-none sm:p-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-x-2">
          <SectionTitle as="h2">
            {stage ? t(`trace.group.${stage.id}`) : t('deployRail.raw')}
          </SectionTitle>
          {stage ? (
            <span className="text-xs text-muted-foreground">
              {t(`deployRail.status.${stage.status}`)}
              {stage.durationMs
                ? `, ${formatStepDuration(stage.durationMs)}`
                : ''}
            </span>
          ) : null}
        </div>
        {!stage || stage.id === 'build' ? (
          <LogTools
            appName={props.appName}
            deployId={props.deployId}
            streamStatus={props.streamStatus}
          />
        ) : null}
      </div>

      {stage && stage.id !== 'build' ? (
        stage.events.length > 0 ? (
          <StepLines
            events={stage.events}
            showService={props.showService}
            live={rail.outcome === 'deploying'}
            fix={props.attempt.failure?.suggested_fix}
          />
        ) : (
          <p className="text-sm text-muted-foreground">
            {t(
              rail.outcome === 'deploying'
                ? 'deployRail.notStarted'
                : 'deployRail.notReached',
            )}
          </p>
        )
      ) : null}

      {stage?.id === 'build' ? (
        <BuildPane {...props} stage={stage} />
      ) : stage ? (
        own.length > 0 ? (
          <section aria-label={t('deployRail.stageLog')}>
            <Terminal
              {...props}
              key={stage.id}
              lines={own}
              height="h-48"
              empty={t('deployRail.noLines')}
            />
          </section>
        ) : null
      ) : lines.length > 0 ? (
        <Terminal
          {...props}
          key="raw"
          linkable
          height={heightFor(lines.length)}
          empty={t('deployRail.noLines')}
        />
      ) : (
        <p className="text-sm text-muted-foreground">
          {t(
            props.finished
              ? 'deployRail.emptyFinished'
              : 'deployRail.emptyWaiting',
          )}
        </p>
      )}
    </div>
  )
}

// ref: 1b869d371b70
