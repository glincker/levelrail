import { LoadError } from '@/components/LoadError'
import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { OctagonAlertGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { restartFact, type HealthVerdict } from '../../lib/healthVerdict'
import type { AppStatus } from '../../queries/appStatus'
import { appRestartsQueryOptions } from '../../queries/restartHistory'
import { deployAttemptsQueryOptions } from '../../queries/deployAttempts'
import type { AppDetail } from '../../types/appDetail'
import type { ReconcileCondition } from '../../types/deploy'
import type { AppHealthExplain } from '../../types/healthExplain'
import type { AppHealthScore } from '../../types/healthScore'
import { RelativeTime } from '../kit/RelativeTime'
import { TONE } from '../kit/tone'
import { FixButton } from '../settingsKit/FixButton'
import { CategoryLink } from './CategoryLink'
import { DetectProbe } from './DetectProbe'
import { logWindow } from './logWindow'
import { RaiseMemoryButton } from './RaiseMemoryButton'
import { RestartFix } from './RestartFix'
import type { HealthActions } from './useHealthActions'

interface Problem {
  key: string
  severity: 'danger' | 'warning'
  title: string
  detail?: ReactNode
  fixes: ReactNode
}

interface Props {
  app: AppDetail
  verdict: HealthVerdict
  explain?: AppHealthExplain
  status?: AppStatus
  restartTimes?: string[]
  score?: AppHealthScore
  conditions: ReconcileCondition[]
  actions: HealthActions
  onEditProbe: () => void
}

/** One row per thing that is wrong, each with its fix beside it. */
export function HealthProblems(props: Readonly<Props>) {
  const { t } = useTranslation('settingsKit')
  const problems = useProblems(props)
  // Same cache entries as useProblems, read here to report a failed load.
  const attempts = useQuery(deployAttemptsQueryOptions(props.app.name))
  const restarts = useQuery(appRestartsQueryOptions(props.app.name))
  const failed = [attempts, restarts].find((q) => q.isError && !q.data)
  const loadError = failed ? (
    <LoadError
      error={failed.error}
      onRetry={() => {
        void attempts.refetch()
        void restarts.refetch()
      }}
    />
  ) : null
  if (problems.length === 0) return loadError
  return (
    <section aria-labelledby="health-problems" className="space-y-2">
      <h2 id="health-problems" className="text-sm font-semibold">
        {t('healthPage.problems.title')}
      </h2>
      {loadError}
      <ul className="space-y-2">
        {problems.map((problem) => {
          const tone = TONE[problem.severity]
          const Icon =
            problem.severity === 'danger'
              ? OctagonAlertGlassIcon
              : TriangleAlertGlassIcon
          return (
            <li
              key={problem.key}
              data-problem={problem.key}
              className={cn(
                'flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border bg-card p-3',
                tone.border,
              )}
            >
              <Icon aria-hidden="true" size="1.25rem" className={tone.text} />
              <div className="min-w-0 flex-1 basis-60">
                <p className="text-sm font-semibold">{problem.title}</p>
                {problem.detail ? (
                  <p className="break-words text-xs text-muted-foreground">
                    {problem.detail}
                  </p>
                ) : null}
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {problem.fixes}
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

function useProblems({
  app,
  verdict,
  explain,
  status,
  restartTimes,
  score,
  conditions,
  actions,
  onEditProbe,
}: Props): Problem[] {
  const { t } = useTranslation('settingsKit')
  const { data: attempts } = useQuery(deployAttemptsQueryOptions(app.name))
  const { data: history } = useQuery(appRestartsQueryOptions(app.name))
  // Asleep and stopped are deliberate, so nothing counts as a problem.
  if (verdict.state === 'asleep' || verdict.state === 'stopped') return []

  const problems: Problem[] = []
  const name = app.name
  const logs = (since?: string) => (
    <Link
      to="/apps/$name/logs"
      params={{ name }}
      search={logWindow(since)}
      className={buttonVariants({ variant: 'outline', size: 'sm' })}
    >
      {t('healthPage.action.logs')}
    </Link>
  )

  if (verdict.label === 'nodeOffline' && app.node_id) {
    problems.push({
      key: 'node',
      severity: 'danger',
      title: t('healthPage.state.nodeOffline'),
      detail: app.node_name ?? app.node_id,
      fixes: (
        <Link
          to="/nodes/$id"
          params={{ id: app.node_id }}
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          {t('healthPage.action.openNode')}
        </Link>
      ),
    })
  }

  const check = explain?.failing_check
  if (check) {
    problems.push({
      key: 'probe',
      severity: verdict.state === 'failing' ? 'danger' : 'warning',
      title: t('healthPage.problems.probe'),
      detail: (
        <>
          {check.status_code
            ? t('healthPage.fact.probeCode', {
                target: check.target,
                code: check.status_code,
              })
            : t('healthPage.fact.probeError', {
                target: check.target,
                error: check.error ?? '',
              })}
          {' · '}
          <RelativeTime at={check.since} live />
        </>
      ),
      fixes: (
        <>
          {logs(check.since)}
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={onEditProbe}
          >
            {t('healthPage.action.editProbe')}
          </Button>
          <DetectProbe
            app={name}
            current={app.health?.readiness?.path}
            actions={actions}
          />
        </>
      ),
    })
  }

  const backoff = status?.backoff
  const restarts = restartFact({ explain, status, restartTimes })
  const looping = Boolean(explain?.crashloop || backoff)
  if (looping || restarts) {
    const last = history?.[0]
    const exit =
      last?.exit_code === undefined
        ? attempts?.find((a) => a.exit)?.exit
        : { exit_code: last.exit_code, oom_killed: last.oom_killed }
    const cause = exit
      ? exit.oom_killed
        ? t('healthPage.problems.oom', { code: exit.exit_code })
        : t('healthPage.problems.exit', { code: exit.exit_code })
      : null
    problems.push({
      key: 'restarts',
      severity: looping ? 'danger' : 'warning',
      title: looping
        ? t('healthPage.problems.crash')
        : t('healthPage.problems.restarted'),
      detail: [
        restarts
          ? t(
              restarts.window === 'day'
                ? 'healthPage.fact.restartsDay'
                : 'healthPage.fact.restarts',
              { count: restarts.count },
            )
          : null,
        cause,
        backoff
          ? t('healthPage.problems.retry', {
              seconds: backoff.retry_in_seconds,
            })
          : null,
      ]
        .filter(Boolean)
        .join(' · '),
      fixes: (
        <>
          {exit?.oom_killed ? (
            <RaiseMemoryButton app={name}>
              <Link
                to="/apps/$name/resources"
                params={{ name }}
                className={buttonVariants({ size: 'sm' })}
              >
                {t('healthPage.action.raiseMemory')}
              </Link>
            </RaiseMemoryButton>
          ) : null}
          {logs(verdict.since)}
          {actions.canDeploy ? (
            <RestartFix app={name} onRestart={actions.restart} />
          ) : null}
          {actions.canDeploy && backoff ? (
            <FixButton
              label={t('healthPage.action.stopRetrying')}
              effect={t('healthPage.action.stopRetryingEffect')}
              active
              onFix={actions.stop}
            />
          ) : null}
        </>
      ),
    })
  }

  const deploy = explain?.last_deploy
  if (deploy?.status === 'failed') {
    problems.push({
      key: 'deploy',
      severity: verdict.state === 'failing' ? 'danger' : 'warning',
      title: t('healthPage.problems.deploy'),
      detail: deploy.error || deploy.image,
      fixes: (
        <Link
          to="/apps/$name/deploys/$deployId/logs"
          params={{ name, deployId: deploy.id }}
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          {t('healthPage.action.deployLog')}
        </Link>
      ),
    })
  }

  if (explain?.log_error) {
    problems.push({
      key: 'log',
      severity: 'warning',
      title: t('healthPage.problems.log'),
      detail: <code className="break-all">{explain.log_error}</code>,
      fixes: logs(verdict.since),
    })
  }

  const bad = conditions.find((c) => c.Status === 'False')
  if (bad && problems.length === 0) {
    problems.push({
      key: 'condition',
      severity: verdict.state === 'failing' ? 'danger' : 'warning',
      title: t('healthPage.problems.condition'),
      detail:
        bad.Reason === 'CreateFailed' ? (
          <>
            {bad.Message || bad.Reason}
            <span className="block">
              {t('healthPage.problems.createFailedNext')}
            </span>
          </>
        ) : (
          bad.Message || bad.Reason
        ),
      fixes: logs(bad.LastTransitionTime),
    })
  }

  for (const category of score?.categories ?? []) {
    if (category.status !== 'fail') continue
    // The deploy and restart rows above already cover deploy health.
    if (category.key === 'deploy' && problems.length > 0) continue
    problems.push({
      key: `check-${category.key}`,
      severity: 'warning',
      title: category.label,
      detail: category.reason,
      fixes: <CategoryLink app={name} category={category.key} />,
    })
  }
  return problems
}

// ref: 91b6184473d7
