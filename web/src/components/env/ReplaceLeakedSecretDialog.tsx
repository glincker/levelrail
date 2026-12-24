import { useEffect, useId, useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CircleDashedGlassIcon,
  CircleQuestionMarkGlassIcon,
  CircleXGlassIcon,
  LoaderCircleGlassIcon,
} from '@thesvg/ui-react'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { ProgressBar } from '@/components/ui/progress-ring'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { formatDate } from '../../lib/format'
import {
  followRestart,
  loadLeakPlan,
  PREVIOUS_SUFFIX,
  replaceLeakedSecret,
  restartAndClose,
  trackRun,
  type OnStep,
  type Outcome,
  type Refusal,
  type RunResult,
  type StepId,
  type StepState,
} from '../../lib/replaceLeakedSecret'
import { appKeys } from '../../queries/apps'
import { secretLeaksKey, type SecretLeak } from '../../queries/secretLeaks'
import { rotationKeys } from '../../queries/secretRotation'
import { secretKeys } from '../../queries/secrets'

const STEPS: StepId[] = ['save', 'restart', 'health', 'close']

const STEP_ICON = {
  waiting: <CircleDashedGlassIcon className="size-4 text-muted-foreground" />,
  running: (
    <LoaderCircleGlassIcon className="size-4 animate-spin motion-reduce:animate-none" />
  ),
  done: <CircleCheckGlassIcon className="size-4 text-tone-success" />,
  failed: <CircleXGlassIcon className="size-4 text-tone-danger" />,
  unclear: <CircleQuestionMarkGlassIcon className="size-4 text-tone-warning" />,
}

const CAN_RESTART: Outcome[] = [
  'not_restarted',
  'restart_unclear',
  'restart_failed',
  'timeout',
  'not_closed',
  'same_value',
]

const AFTER_SAVE: Outcome[] = [
  'not_restarted',
  'restart_unclear',
  'health_unclear',
  'timeout',
  'restart_failed',
  'still_printed',
  'not_closed',
  'close_unclear',
]

const UNCLEAR: Outcome[] = [
  'save_unclear',
  'restart_unclear',
  'health_unclear',
  'timeout',
  'close_unclear',
]

// Only a save this run saw confirmed may be reported as a replacement.
function resultKey(outcome: Outcome, save: StepState | undefined) {
  if (outcome !== 'closed' || save === 'done') return outcome
  return save === 'unclear' ? 'closed_unconfirmed' : 'closed_unsaved'
}

function canEnterValue(result: RunResult | null): boolean {
  if (!result) return true
  if (result.outcome === 'save_unclear') return result.readBack !== 'stored'
  return ['save_refused', 'changed', 'same_value'].includes(result.outcome)
}

export default function ReplaceLeakedSecretDialog({
  leak,
  onClose,
}: {
  leak: SecretLeak
  onClose: () => void
}) {
  const { t } = useTranslation('secretLeaks')
  // The finding's own app, never the page's: the page can move on to another app.
  const appName = leak.app
  const queryClient = useQueryClient()
  const canDeploy = useCanDeploy()
  const inputId = useId()
  const [value, setValue] = useState('')
  const [steps, setSteps] = useState<Partial<Record<StepId, StepState>>>({})
  const [result, setResult] = useState<RunResult | null>(null)
  const [busy, setBusy] = useState(false)
  const [storedIsNew, setStoredIsNew] = useState(false)

  const check = useQuery({
    queryKey: ['leak-replace-plan', appName, leak.id],
    queryFn: () => loadLeakPlan(appName, leak.id),
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const plan = check.data?.plan

  useEffect(() => {
    if (!busy) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => {
      window.removeEventListener('beforeunload', warn)
    }
  }, [busy])

  async function run(action: (onStep: OnStep) => Promise<RunResult>) {
    setBusy(true)
    const done = await trackRun(appName, leak.id, () =>
      action((step, state) => {
        setSteps((s) => ({ ...s, [step]: state }))
      }),
    )
    setResult((prev) => ({
      previousExpiresAt: prev?.previousExpiresAt,
      ...done,
    }))
    setBusy(false)
    for (const queryKey of [
      secretLeaksKey(appName),
      secretKeys.list(appName),
      rotationKeys.all,
      appKeys.detail(appName),
    ]) {
      void queryClient.invalidateQueries({ queryKey })
    }
    if (done.outcome === 'changed') void check.refetch()
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    if (!plan || !value || busy) return
    const next = value
    setValue('')
    setStoredIsNew(false)
    setSteps({})
    setResult(null)
    void run((onStep) => replaceLeakedSecret(appName, plan, next, onStep))
  }

  const refusalText = (refusal: Refusal) =>
    t(`replace.refused.${refusal.reason}`, {
      app: appName,
      key: leak.name,
      source:
        refusal.reason === 'shared'
          ? t(`replace.scope.${refusal.source ?? 'project'}`)
          : refusal.source,
    })

  const showForm = Boolean(plan) && canDeploy && !busy && canEnterValue(result)
  const storedByRun = steps.save === 'done'
  const canRestart =
    result &&
    (CAN_RESTART.includes(result.outcome) ||
      (result.outcome === 'save_unclear' && result.readBack === 'stored'))
  const askStoredIsNew = result?.outcome === 'same_value' && canDeploy && !busy
  const doneCount = STEPS.filter((s) => steps[s] === 'done').length
  const tone =
    result?.outcome === 'closed'
      ? storedByRun
        ? 'success'
        : 'warning'
      : result && UNCLEAR.includes(result.outcome)
        ? 'warning'
        : 'danger'

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (open) return
        setValue('')
        onClose()
      }}
      keepOpenOnOutsidePress
      size="md"
      title={t('replace.title', { key: leak.name })}
      subtitle={t('replace.found', {
        app: appName,
        count: leak.count,
        when: formatDate(leak.last_seen, ''),
      })}
    >
      <form onSubmit={submit} className="space-y-3">
        {check.isPending ? (
          <p role="status" className="text-muted-foreground">
            {t('replace.checking')}
          </p>
        ) : null}
        {check.isError ? (
          <Alert variant="danger">
            <p>{t('replace.checkFailed')}</p>
            <p className="break-words text-xs">{check.error.message}</p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="mt-1 justify-self-start"
              onClick={() => void check.refetch()}
            >
              {t('replace.checkAgain')}
            </Button>
          </Alert>
        ) : null}
        {check.data?.refusal && !result && !busy ? (
          <Alert variant="warning">{refusalText(check.data.refusal)}</Alert>
        ) : null}
        {plan && !canDeploy ? (
          <Alert variant="warning">{t('replace.noPermission')}</Alert>
        ) : null}

        {plan ? (
          <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
            <li>{t('replace.willRestart', { app: appName })}</li>
            <li>
              {plan.graceHours === 0
                ? t('replace.oldNotKept')
                : plan.graceHours
                  ? t('replace.oldKeptHours', {
                      name: `${plan.key}${PREVIOUS_SUFFIX}`,
                      hours: plan.graceHours,
                    })
                  : t('replace.oldKept', {
                      name: `${plan.key}${PREVIOUS_SUFFIX}`,
                    })}
            </li>
            <li>{t('replace.revoke')}</li>
          </ul>
        ) : null}

        {plan && showForm
          ? plan.warnings.map((w) => (
              <Alert key={w.reason} variant="warning">
                {t(`replace.warning.${w.reason}`, {
                  app: appName,
                  key: leak.name,
                  source: w.source,
                })}
              </Alert>
            ))
          : null}

        {showForm ? (
          <div className="space-y-1.5">
            <Label htmlFor={inputId}>
              {t('replace.newValue', { key: leak.name })}
            </Label>
            <Input
              id={inputId}
              type="password"
              value={value}
              autoComplete="new-password"
              spellCheck={false}
              className="font-mono"
              onChange={(event) => {
                setValue(event.target.value)
              }}
            />
          </div>
        ) : null}

        {steps.save || steps.restart ? (
          <div className="space-y-2">
            <ProgressBar
              value={(doneCount / STEPS.length) * 100}
              label={t('replace.progress')}
            />
            <ol aria-live="polite" className="flex flex-wrap gap-x-4 gap-y-1">
              {STEPS.map((step) => (
                <li key={step} className="flex items-center gap-1.5">
                  <span aria-hidden="true">
                    {STEP_ICON[steps[step] ?? 'waiting']}
                  </span>
                  <span>{t(`replace.step.${step}`)}</span>
                  <span className="text-xs text-muted-foreground">
                    {t(`replace.state.${steps[step] ?? 'waiting'}`)}
                  </span>
                </li>
              ))}
            </ol>
          </div>
        ) : null}

        {result && !busy ? (
          <Alert variant={tone}>
            <p>
              {result.refusal
                ? refusalText(result.refusal)
                : t(`replace.result.${resultKey(result.outcome, steps.save)}`, {
                    app: appName,
                    key: leak.name,
                  })}
            </p>
            {result.readBack ? (
              <p>{t(`replace.readBack.${result.readBack}`)}</p>
            ) : null}
            {AFTER_SAVE.includes(result.outcome) ? (
              <p>
                {t(storedByRun ? 'replace.storedOpen' : 'replace.stillOpen')}
              </p>
            ) : null}
            {result.outcome === 'closed' && result.previousExpiresAt ? (
              <p>
                {t('replace.previousUntil', {
                  name: `${leak.name}${PREVIOUS_SUFFIX}`,
                  when: formatDate(result.previousExpiresAt, ''),
                })}
              </p>
            ) : null}
            {result.detail ? (
              <p className="break-words text-xs text-muted-foreground">
                {result.detail}
              </p>
            ) : null}
          </Alert>
        ) : null}

        {askStoredIsNew ? (
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={storedIsNew}
              onCheckedChange={(checked) => {
                setStoredIsNew(checked)
              }}
            />
            {t('replace.storedIsNew', { key: leak.name })}
          </label>
        ) : null}

        <ModalFooter status={busy ? t('replace.running') : null}>
          <Button
            type="button"
            variant="ghost"
            onClick={() => {
              setValue('')
              onClose()
            }}
          >
            {t(result?.outcome === 'closed' ? 'replace.done' : 'replace.close')}
          </Button>
          {result?.deploy && !busy ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                const deploy = result.deploy
                if (!deploy) return
                void run((onStep) =>
                  followRestart(appName, leak.id, deploy, onStep),
                )
              }}
            >
              {t('replace.checkAgain')}
            </Button>
          ) : null}
          {canRestart && canDeploy && !busy ? (
            <Button
              type="button"
              variant="outline"
              disabled={askStoredIsNew && !storedIsNew}
              onClick={() => {
                setValue('')
                setSteps((s) => ({ save: s.save }))
                void run((onStep) => restartAndClose(appName, leak.id, onStep))
              }}
            >
              {t('replace.restartAndClose')}
            </Button>
          ) : null}
          {showForm ? (
            <Button type="submit" disabled={!value}>
              {t('replace.submit')}
            </Button>
          ) : null}
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 0c07f895d726
