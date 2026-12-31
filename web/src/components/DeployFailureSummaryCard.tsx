import { useTranslation } from 'react-i18next'
import { useId, useState, type ReactNode } from 'react'
import { FieldLabel } from '@/components/ui/typography'
import {
  CircleAlertGlassIcon,
  LightbulbGlassIcon,
  RotateCcwGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import type { LogLine } from '../hooks/useLogStream'
import type { ReconcileCondition } from '../types/deploy'
import type { DeployAttempt } from '../types/deployAttempt'
import type { DeployStage } from '../lib/deployStages'
import {
  findLastGoodAttempt,
  summarizeDeployFailure,
} from '../lib/deployFailureSummary'
import { useRedeployApp } from '../hooks/useRedeployApp'
import { EnvContractFailure } from './env/EnvContractFailure'
import { DiagnosisFixes } from './DiagnosisFixes'
import { HealthCheckFix } from './HealthCheckFix'
import { CopyReportButton } from './deployDetail/CopyReportButton'
import { DeployFixRow } from './deployDetail/DeployFixRow'
import { useDeployDetailT } from './deployDetail/useDeployDetailT'
import { useTriggerDeploy } from '../queries/deploys'
import { useDeployDetail } from '../queries/deployDetail'
import { useGitSource } from '../queries/gitSources'
import { useRebuildApp } from '../queries/rebuildApp'
import { recommendNextAction } from '../lib/deployNextAction'
import { detectPortMismatch } from '../lib/portMismatch'
import { DeployNextAction } from './deployDetail/DeployNextAction'
import { useSwapAvailable } from './deployDetail/useSwapAvailable'
import { useAbilities } from '../hooks/useAbilities'
import { RetrySplitButton } from './RetrySplitButton'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { TruncatedText } from '@/components/ui/TruncatedText'

const MESSAGE_PREVIEW_CHARS = 240

// "What went wrong" card shown above a failed attempt's details. Cause
// and fix come from heuristic log rules, so they are labelled "likely".
export function DeployFailureSummaryCard({
  appName,
  attempt,
  attempts,
  stages,
  conditions,
  lines,
  extraActions,
  onViewLogs,
}: {
  appName: string
  attempt: DeployAttempt
  attempts: DeployAttempt[]
  stages: DeployStage[]
  conditions: ReconcileCondition[]
  lines: LogLine[]
  // Slot for additional recovery actions (e.g. a retry menu) next to the built-in ones.
  extraActions?: ReactNode
  // The page owns where the log lives.
  onViewLogs: () => void
}) {
  useTranslation('buildAdvice', { useSuspense: false })
  const { t } = useDeployDetailT()
  const headingId = useId()
  const messageId = useId()
  const [expanded, setExpanded] = useState(false)
  const retry = useRedeployApp(appName, attempt.image, {
    rerunOf: attempt.id,
  })
  const rollback = useTriggerDeploy(appName)
  const rebuild = useRebuildApp(appName)
  const { data: gitSource } = useGitSource(appName)
  // The single-deploy endpoint classifies with logs and exit state; the list row only has the attempt record.
  const { data: detail } = useDeployDetail(appName, attempt.id, true)
  const { can } = useAbilities()
  const swapAvailable = useSwapAvailable(
    (detail?.failure ?? attempt.failure)?.code === 'build_out_of_memory' &&
      can('root'),
  )

  const summary = summarizeDeployFailure({
    stages,
    conditions,
    lines,
    attempt,
    failure: detail?.failure ?? attempt.failure,
  })
  if (!summary) {
    return null
  }
  const lastGood = findLastGoodAttempt(attempts, attempt)
  const port = detectPortMismatch(summary.message, attempt.error)
  const next = recommendNextAction({
    portMismatch: port !== null,
    licenseBlocked: /refused license/i.test(attempt.error ?? summary.message),
    stageKey: summary.stageKey,
    causeId: summary.cause?.id,
    hasLastGood: Boolean(lastGood),
    hasFix: Boolean(summary.cause) || Boolean(summary.fixes?.length),
    canFreeDisk: can('root'),
    swapAvailable,
  })
  const long = summary.message.length > MESSAGE_PREVIEW_CHARS
  const shown =
    long && !expanded
      ? `${summary.message.slice(0, MESSAGE_PREVIEW_CHARS)}...`
      : summary.message

  const runRebuild = (noCache: boolean) => {
    rebuild.mutate(
      { noCache, rerunOf: attempt.id },
      {
        onSuccess: () => {
          toast.add({
            title: noCache ? t('rebuild.startedNoCache') : t('rebuild.started'),
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({ title: error.message, type: 'error' })
        },
      },
    )
  }

  const rollBack = () => {
    if (!lastGood) return
    rollback.mutate(
      { image: lastGood.image },
      {
        onSuccess: () => {
          toast.add({
            title: t('failureExtra.rollbackTriggered'),
            description: t('failureExtra.redeploying', {
              image: lastGood.image,
            }),
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({ title: error.message, type: 'error' })
        },
      },
    )
  }

  // A build failure left no new image, so a git app builds again.
  const retryAfterFix = () => {
    if (summary.stageKey === 'build' && gitSource) runRebuild(false)
    else retry.redeploy()
  }

  const retrySplit = (
    <RetrySplitButton
      pending={retry.isPending || rebuild.isPending}
      canRebuild={gitSource !== undefined}
      noCacheSupported={gitSource?.build_type === 'dockerfile'}
      onRetry={retry.redeploy}
      onRebuild={() => {
        runRebuild(false)
      }}
      onRebuildNoCache={() => {
        runRebuild(true)
      }}
    />
  )

  return (
    <section aria-labelledby={headingId}>
      <div className="space-y-3">
        <h2
          id={headingId}
          className="flex items-center gap-2 text-sm font-semibold text-foreground"
        >
          <CircleAlertGlassIcon
            className="size-5 text-destructive"
            aria-hidden="true"
          />
          {t('failureCard.title')}
        </h2>
        <dl className="space-y-3 text-sm">
          <div>
            <FieldLabel as="dt">{t('failureCard.stage')}</FieldLabel>
            <dd className="mt-1 text-foreground">{summary.stageLabel}</dd>
          </div>
          <div>
            <FieldLabel as="dt">{t('failureCard.error')}</FieldLabel>
            <dd className="mt-1">
              <p
                id={messageId}
                className="break-words whitespace-pre-wrap rounded bg-muted px-2 py-1.5 font-mono text-xs text-foreground"
              >
                {shown}
              </p>
              {long ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  className="mt-1"
                  aria-expanded={expanded}
                  aria-controls={messageId}
                  onClick={() => setExpanded((v) => !v)}
                >
                  {expanded
                    ? t('failureCard.showLess')
                    : t('failureCard.showMore')}
                </Button>
              ) : null}
            </dd>
          </div>
          {summary.cause ? (
            <div>
              <FieldLabel as="dt" className="flex items-center gap-1">
                <LightbulbGlassIcon className="size-5" aria-hidden="true" />
                {t('failureExtra.causeTitle')}
              </FieldLabel>
              <dd className="mt-1 text-foreground">
                <p className="font-medium">{summary.cause.title}</p>
                <p className="text-muted-foreground">{summary.cause.hint}</p>
                {summary.evidence ? (
                  <TruncatedText
                    as="p"
                    text={summary.evidence}
                    className="mt-1 truncate font-mono text-xs text-muted-foreground"
                  />
                ) : null}
                {summary.docsUrl?.startsWith('https://') ? (
                  <a
                    href={summary.docsUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="mt-1 inline-block text-xs underline underline-offset-2"
                  >
                    {t('fix.docs')}
                  </a>
                ) : null}
              </dd>
            </div>
          ) : null}
        </dl>
        <EnvContractFailure
          appName={appName}
          code={(detail?.failure ?? attempt.failure)?.code}
          message={summary.message}
        />
        <HealthCheckFix
          code={(detail?.failure ?? attempt.failure)?.code}
          appName={appName}
          deployId={attempt.id}
        />
        <DiagnosisFixes appName={appName} deployId={attempt.id} />
        <DeployFixRow
          appName={appName}
          stage={summary.stageKey}
          causeId={summary.cause?.id}
          fixes={summary.fixes}
          deployId={attempt.id}
        />
        <DeployNextAction
          kind={next}
          pending={retry.isPending || rollback.isPending}
          rollbackImage={lastGood?.image}
          onLogs={onViewLogs}
          onRollback={rollBack}
          retryControl={retrySplit}
          portFix={
            port
              ? {
                  appName,
                  port: port.actual,
                  image: attempt.image,
                  rerunOf: attempt.id,
                }
              : undefined
          }
          disk={{
            appName,
            buildFailed: summary.stageKey === 'build',
            onRetry: retryAfterFix,
          }}
          swap={{ onRetry: retryAfterFix }}
          license={{ appName }}
          registry={{
            appName,
            image: attempt.image,
            code: summary.cause?.id,
            rerunOf: attempt.id,
          }}
        />
        <div className="flex flex-wrap items-center gap-2">
          {next === 'logs' ? null : (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={onViewLogs}
            >
              <TerminalGlassIcon size="1.4em" aria-hidden="true" />
              {t('failureExtra.viewLogs')}
            </Button>
          )}
          {next === 'retry' || next === 'fix' ? null : retrySplit}
          {lastGood && next !== 'rollback' ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={rollback.isPending}
              onClick={rollBack}
            >
              <RotateCcwGlassIcon size="1.4em" aria-hidden="true" />
              {t('failureExtra.rollbackLastGood')}
            </Button>
          ) : null}
          <CopyReportButton
            getInput={() => ({
              appName,
              deployId: attempt.id,
              stageLabel: summary.stageLabel,
              error: summary.message,
              causeTitle: summary.cause?.title,
              causeHint: summary.cause?.hint,
              lines: lines.map((l) => l.line),
              config: {
                Image: attempt.image,
                Source: attempt.source,
                Branch: attempt.branch,
                Commit: attempt.commit_sha?.slice(0, 12),
                Framework: attempt.detected_framework,
              },
            })}
          />
          {extraActions}
        </div>
        {lastGood ? (
          <p className="text-xs text-muted-foreground">
            {t('rollback.note', { image: lastGood.image })}
          </p>
        ) : null}
      </div>
    </section>
  )
}
