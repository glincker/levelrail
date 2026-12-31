import { CountdownGlassIcon, PackageGlassIcon } from '@thesvg/ui-react'
import { useQuery } from '@tanstack/react-query'
import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { EffectiveConfigPanel } from '../EffectiveConfigPanel'
import { BuildLogHints } from '../BuildLogHints'
import { ContextSizeHint } from './ContextSizeHint'
import { LogTerminal } from '../LogTerminal'
import type { LogLine } from '../../hooks/useLogStream'
import type { DeployAttempt } from '../../types/deployAttempt'
import type { GitSourceResource } from '../../types/gitSource'
import { buildStagesQueryOptions } from '../../queries/buildStages'
import { parseBuildCacheStats } from '../../lib/buildCacheStats'
import { analyzeBuildLog, type BuildStep } from '../../lib/buildLogPhases'
import { BuildPhaseChips, type PhaseFilter } from './BuildPhaseChips'
import { BuildStepList } from './BuildStepList'
import { deployLogLineURL } from '../../lib/logPermalink'
import { useDeployDetailT } from './useDeployDetailT'
import { Summary } from '@/components/ui/summary'
import { ClipReveal } from '@/components/ui/ClipReveal'

function heightFor(count: number): string {
  if (count <= 12) return 'h-80'
  if (count <= 40) return 'h-[50dvh] min-h-96 max-h-[40rem]'
  return 'h-[65dvh] min-h-96 max-h-[48rem]'
}

function Fact({ label, value }: { label: string; value?: string }) {
  if (!value) return null
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="truncate font-mono text-sm text-foreground">
        <ClipReveal text={value} />
        {value}
      </dd>
    </div>
  )
}

/** BuildTab pairs a source summary with the log, or an honest empty state. */
export function BuildTab({
  appName,
  deployId,
  attempt,
  gitSource,
  lines,
  noBuildStep,
  finished,
  isPaused,
  pause,
  resume,
  part = 'all',
}: {
  appName: string
  deployId: string
  attempt: DeployAttempt
  gitSource?: GitSourceResource
  lines: LogLine[]
  noBuildStep: boolean
  finished: boolean
  isPaused: boolean
  pause: () => void
  resume: () => void
  /** Which half to render when the run page stacks sections. */
  part?: 'all' | 'summary' | 'logs'
}) {
  const { t } = useDeployDetailT()
  const { t: tc } = useTranslation('deployContexts')
  const builder = gitSource
    ? t(`build.builderValue.${gitSource.build_type}`)
    : undefined
  const cacheStats = useMemo(() => parseBuildCacheStats(lines), [lines])
  const analysis = useMemo(() => analyzeBuildLog(lines), [lines])
  const stageData = useQuery(buildStagesQueryOptions(appName, deployId)).data
  const [phase, setPhase] = useState<PhaseFilter>('all')
  const [scrollTarget, setScrollTarget] = useState<{ id: number } | null>(null)
  const shownLines = useMemo(
    () =>
      phase === 'all'
        ? lines
        : lines.filter((_, i) => analysis.linePhases[i] === phase),
    [lines, analysis, phase],
  )
  const jumpToStep = useCallback(
    (step: BuildStep) => {
      const target = lines[step.firstLine]
      if (!target) return
      if (phase !== 'all' && analysis.linePhases[step.firstLine] !== phase) {
        setPhase('all')
      }
      setScrollTarget({ id: target.id })
    },
    [lines, analysis, phase],
  )
  const detected = [attempt.detected_framework, builder]
    .filter(Boolean)
    .join(', ')
  const hasSource =
    gitSource?.repo_url ||
    attempt.commit_sha ||
    attempt.branch ||
    attempt.detected_framework ||
    builder

  const emptyKind = noBuildStep
    ? 'noStep'
    : finished
      ? 'notCaptured'
      : 'waiting'

  return (
    <div className="space-y-3">
      {part !== 'logs' && hasSource ? (
        <section
          aria-label={t('build.source')}
          className="rounded-lg border border-border p-4"
        >
          {detected ? (
            <p className="mb-3 text-sm text-foreground">
              {t('build.detected', { value: detected })}
              {builder ? (
                <span className="text-muted-foreground">
                  {`. ${t('build.detectedBuilder')}`}
                </span>
              ) : null}
            </p>
          ) : null}
          <dl className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <Fact label={t('build.repo')} value={gitSource?.repo_url} />
            <Fact
              label={t('build.branch')}
              value={attempt.branch || gitSource?.branch}
            />
            <Fact
              label={t('build.commit')}
              value={attempt.commit_sha?.slice(0, 12)}
            />
            <Fact label={t('build.builder')} value={builder} />
            <Fact
              label={t('build.framework')}
              value={attempt.detected_framework}
            />
            <Fact label={t('build.image')} value={attempt.image} />
          </dl>
        </section>
      ) : null}

      {part === 'summary' ? null : lines.length > 0 ? (
        <>
          <p
            className="text-sm text-muted-foreground"
            data-testid="build-cache"
          >
            {cacheStats
              ? t('cache.summary', {
                  cached: cacheStats.cached,
                  total: cacheStats.total,
                })
              : t('cache.unknown')}
          </p>
          <BuildLogHints lines={lines} />
          <ContextSizeHint lines={lines} />
          <BuildPhaseChips
            analysis={analysis}
            active={phase}
            onSelect={setPhase}
          />
          <BuildStepList
            analysis={analysis}
            onJump={jumpToStep}
            stages={stageData?.stages}
          />
          <LogTerminal
            lines={shownLines}
            scrollTarget={scrollTarget}
            isPaused={isPaused}
            pause={pause}
            resume={resume}
            heightClassName={heightFor(lines.length)}
            isFinished={finished}
            foldSteps
            lineLink={(range) => deployLogLineURL(appName, deployId, range)}
          />
        </>
      ) : (
        <div className="flex items-start gap-3 rounded-lg border border-dashed border-border p-4">
          {emptyKind === 'waiting' ? (
            <CountdownGlassIcon
              className="mt-0.5 size-6 shrink-0 text-muted-foreground"
              aria-hidden="true"
            />
          ) : (
            <PackageGlassIcon
              className="mt-0.5 size-6 shrink-0 text-muted-foreground"
              aria-hidden="true"
            />
          )}
          <div className="space-y-1">
            <p className="text-sm font-medium text-foreground">
              {t(`build.empty.${emptyKind}Title`)}
            </p>
            <p className="text-sm text-muted-foreground">
              {t(`build.empty.${emptyKind}Body`)}
            </p>
          </div>
        </div>
      )}
      {part !== 'logs' ? (
        <details className="rounded-lg border border-border p-3">
          <Summary className="text-sm font-medium text-foreground">
            {tc('effective.title')}
          </Summary>
          <div className="pt-3">
            <EffectiveConfigPanel appName={appName} />
          </div>
        </details>
      ) : null}
    </div>
  )
}
