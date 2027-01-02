import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  CirclePauseGlassIcon,
  WrenchGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { ModalShell } from '@/components/ui/modal-shell'
import { cn } from '@/lib/utils'
import type { Problem } from '../../lib/dashboardProblems'
import type { ActionSpec } from '../../lib/fleetSuggestions'
import type { RunResult } from '../../lib/rowRuns'

// Only actions that add a record or run a job. Restart and redeploy stay single, and a copy
// retry needs a password, so neither is ever batched.
type SafeSpec = Extract<
  ActionSpec,
  { kind: 'backup-now' | 'drill-now' | 'run-task' }
>

interface Step {
  id: string
  spec: SafeSpec
}

// A problem's name can be its whole headline, so the change line names the target.
function targetOf(spec: SafeSpec): string {
  return spec.kind === 'run-task' ? spec.app : spec.database
}

type State = RunResult['state'] | 'waiting' | 'running'

function isSafe(spec: ActionSpec): spec is SafeSpec {
  return (
    spec.kind === 'backup-now' ||
    spec.kind === 'drill-now' ||
    spec.kind === 'run-task'
  )
}

function StateMark({ state }: { state: State }) {
  if (state === 'running') return <LevelrailLoader size="row" decorative />
  if (state === 'done')
    return <CircleCheckGlassIcon className="size-5 text-tone-success" />
  if (state === 'failed')
    return <CircleXGlassIcon className="size-5 text-tone-danger" />
  return <CirclePauseGlassIcon className="size-5 text-muted-foreground" />
}

export function FixSafeProblems({ problems }: { problems: Problem[] }) {
  const { t } = useTranslation('dashboard')
  const queryClient = useQueryClient()
  // A snapshot, so rows stay put while finished runs drop problems from the list.
  const [steps, setSteps] = useState<Step[] | null>(null)
  const [results, setResults] = useState<
    Record<string, { state: State; error?: string }>
  >({})
  const [started, setStarted] = useState(false)
  const [running, setRunning] = useState(false)

  const safe: Step[] = problems.flatMap((p) =>
    isSafe(p.action.spec) ? [{ id: p.id, spec: p.action.spec }] : [],
  )
  const needsPassword = problems.some(
    (p) => p.action.spec.kind === 'copy-retry',
  )
  if (safe.length === 0 && steps === null) return null

  async function run(list: Step[]) {
    setStarted(true)
    setRunning(true)
    const { runRowAction, runTaskAction } = await import('../../lib/rowRuns')
    for (const step of list) {
      setResults((r) => ({ ...r, [step.id]: { state: 'running' } }))
      const { spec } = step
      const result =
        spec.kind === 'run-task'
          ? await runTaskAction(spec.app, spec.taskId, queryClient, t)
          : await runRowAction(spec.kind, spec.database, queryClient, t)
      setResults((r) => ({ ...r, [step.id]: result }))
    }
    setRunning(false)
  }

  return (
    <>
      <Button
        size="sm"
        aria-haspopup="dialog"
        onClick={() => {
          if (!running) {
            setSteps(safe)
            setResults({})
            setStarted(false)
          }
        }}
      >
        <WrenchGlassIcon size="1.4em" />
        {t('fixSafe.button', { count: safe.length })}
      </Button>
      {steps ? (
        <ModalShell
          open
          onOpenChange={(open) => {
            // Runs carry on and report through notices if the dialog closes.
            if (!open) setSteps(null)
          }}
          size="md"
          title={t('fixSafe.title')}
          subtitle={t('fixSafe.description')}
          footer={
            started && !running ? (
              <Button
                onClick={() => {
                  setSteps(null)
                }}
              >
                {t('fixSafe.close')}
              </Button>
            ) : (
              <Button disabled={running} onClick={() => void run(steps)}>
                {running
                  ? t('fixSafe.pending')
                  : t('fixSafe.confirm', { count: steps.length })}
              </Button>
            )
          }
        >
          <ul className="space-y-2">
            {steps.map((step) => {
              const result = results[step.id]
              const state = result?.state ?? 'waiting'
              return (
                <li
                  key={step.id}
                  className="flex items-center gap-3 rounded-xl border border-border p-3"
                >
                  <span aria-hidden="true" className="flex shrink-0">
                    <StateMark state={state} />
                  </span>
                  <span className="min-w-0 flex-1 text-sm break-words">
                    {t(`fixSafe.change.${step.spec.kind}`, {
                      name: targetOf(step.spec),
                    })}
                    {result?.error ? (
                      <span className="block text-xs text-tone-danger">
                        {result.error}
                      </span>
                    ) : null}
                  </span>
                  {started ? (
                    <span
                      role="status"
                      className={cn(
                        'shrink-0 text-xs font-medium',
                        state === 'failed'
                          ? 'text-tone-danger'
                          : 'text-muted-foreground',
                      )}
                    >
                      {t(`fixSafe.state.${state}`)}
                    </span>
                  ) : null}
                </li>
              )
            })}
          </ul>
          {needsPassword ? (
            <p className="mt-3 text-xs text-muted-foreground">
              {t('fixSafe.copyNote')}
            </p>
          ) : null}
        </ModalShell>
      ) : null}
    </>
  )
}

// ref: e7f5a713d585
