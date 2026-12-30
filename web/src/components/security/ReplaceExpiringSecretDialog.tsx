import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { useEffect, useId, useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useBlocker, useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CircleDashedGlassIcon,
  CircleQuestionMarkGlassIcon,
  CircleXGlassIcon,
} from '@thesvg/ui-react'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  followRestart,
  loadReplacePlan,
  readWaiting,
  restartAndFollow,
  saveExpiry,
  saveValue,
  type DateResult,
  type Refusal,
  type RestartResult,
  type SaveResult,
  type Waiting,
} from '../../lib/replaceExpiringSecret'
import { EnvOverrideWarnings } from '../EnvOverrideWarnings'
import { minExpiryDate } from '../../lib/secretExpiry'
import { appKeys } from '../../queries/apps'
import { secretKeys } from '../../queries/secrets'

type Step = 'save' | 'date' | 'restart'
type StepState = 'running' | 'done' | 'failed' | 'unclear'

const STEPS: Step[] = ['save', 'date', 'restart']

const STEP_ICON = {
  waiting: <CircleDashedGlassIcon className="size-4 text-muted-foreground" />,
  running: <LevelrailLoader size="inline" decorative />,
  done: <CircleCheckGlassIcon className="size-4 text-tone-success" />,
  failed: <CircleXGlassIcon className="size-4 text-tone-danger" />,
  unclear: <CircleQuestionMarkGlassIcon className="size-4 text-tone-warning" />,
}

// A redirect to sign in must never be held back by a running change.
function LeaveGuard({ busy }: Readonly<{ busy: boolean }>) {
  useBlocker({
    shouldBlockFn: ({ next }: { next: { pathname: string } }) =>
      next.pathname !== '/login',
    disabled: !busy,
    enableBeforeUnload: false,
  })
  return null
}

const stateOf = (outcome: string): StepState => {
  if (['saved', 'dated', 'restarted'].includes(outcome)) return 'done'
  return outcome.endsWith('unclear') || outcome === 'timeout'
    ? 'unclear'
    : 'failed'
}

// Only a confirmed save reports what happened to the date.
function resultKey(saved: SaveResult, dated: DateResult | null) {
  if (saved.outcome === 'saved') return dated?.outcome ?? 'saved'
  return saved.outcome === 'refused' ? 'changed' : saved.outcome
}

export default function ReplaceExpiringSecretDialog({
  appName,
  secretKey,
  onClose,
}: Readonly<{ appName: string; secretKey: string; onClose: () => void }>) {
  const { t } = useTranslation('secretRotation')
  const queryClient = useQueryClient()
  // No router (isolated component tests) means nothing to block.
  const router = useRouter({ warn: false })
  const valueId = useId()
  const dateId = useId()
  const [value, setValue] = useState('')
  const [date, setDate] = useState('')
  const [never, setNever] = useState(false)
  const [unlock, setUnlock] = useState(false)
  const [now] = useState(() => Date.now())
  const [steps, setSteps] = useState<Partial<Record<Step, StepState>>>({})
  const [saved, setSaved] = useState<SaveResult | null>(null)
  const [dated, setDated] = useState<DateResult | null>(null)
  const [restarted, setRestarted] = useState<RestartResult | null>(null)
  const [waiting, setWaiting] = useState<Waiting | undefined>()
  const [waitingChanged, setWaitingChanged] = useState(false)
  const [busy, setBusy] = useState(false)

  const check = useQuery({
    queryKey: ['expiring-secret-replace-plan', appName, secretKey],
    queryFn: () => loadReplacePlan(appName, secretKey),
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

  const mark = (step: Step, state: StepState) => {
    setSteps((s) => ({ ...s, [step]: state }))
  }

  function refresh() {
    for (const queryKey of [
      secretKeys.list(appName),
      ['secrets', 'expiring'],
      appKeys.detail(appName),
    ]) {
      void queryClient.invalidateQueries({ queryKey })
    }
  }

  async function storeDate() {
    mark('date', 'running')
    const result = await saveExpiry(appName, secretKey, never ? '' : date)
    mark('date', stateOf(result.outcome))
    setDated(result)
  }

  async function replace(next: string) {
    if (!plan) return
    setBusy(true)
    mark('save', 'running')
    const result = await saveValue(appName, plan, next, plan.locked && unlock)
    mark('save', stateOf(result.outcome))
    setSaved(result)
    // The date moves only after a confirmed save, or the warning would hide a live old value.
    if (result.outcome === 'saved') {
      await storeDate()
      setWaiting(await readWaiting(appName, secretKey))
    } else {
      setUnlock(false)
      await check.refetch()
    }
    setBusy(false)
    refresh()
  }

  async function retryDate() {
    setBusy(true)
    await storeDate()
    setBusy(false)
    refresh()
  }

  async function restart(action: () => Promise<RestartResult>) {
    setBusy(true)
    mark('restart', 'running')
    const result = await action()
    mark('restart', stateOf(result.outcome))
    setRestarted(result)
    setBusy(false)
    refresh()
  }

  // Changes saved since the list was shown need a second click.
  async function confirmRestart() {
    setBusy(true)
    const fresh = await readWaiting(appName, secretKey)
    // A list shown as unknown was already accepted as everything.
    const changed =
      waiting !== undefined &&
      (!fresh ||
        fresh.keys.some((k) => !waiting.keys.includes(k)) ||
        (fresh.unnamed && !waiting.unnamed) ||
        (fresh.redeploy && !waiting.redeploy))
    setWaiting(fresh)
    setWaitingChanged(changed)
    if (changed) {
      setBusy(false)
      return
    }
    await restart(() => restartAndFollow(appName))
  }

  const stored = saved?.outcome === 'saved'
  const showForm = Boolean(plan) && !stored && !busy
  const dateFailed = stored && dated !== null && dated.outcome !== 'dated'
  const dateReady = never || date >= minExpiryDate(now)
  const ready = value !== '' && dateReady && (!plan?.locked || unlock)
  const canRestart =
    stored &&
    plan &&
    !plan.buildTime &&
    !plan.suspended &&
    restarted?.outcome !== 'restarted' &&
    !restarted?.deployId

  function submit(event: FormEvent) {
    event.preventDefault()
    if (!ready || busy || stored) return
    const next = value
    setValue('')
    setSteps({})
    setSaved(null)
    setDated(null)
    void replace(next)
  }

  function close() {
    if (busy) return
    setValue('')
    onClose()
  }

  const refusalText = (refusal: Refusal) =>
    t(`expiry.replace.refused.${refusal.reason}`, {
      app: appName,
      key: secretKey,
      source: refusal.source,
    })

  const details = [saved?.detail, dated?.detail, restarted?.detail].filter(
    Boolean,
  )

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) close()
      }}
      keepOpenOnOutsidePress
      size="md"
      title={t('expiry.replace.title', { key: secretKey })}
      subtitle={t('expiry.replace.subtitle', { app: appName })}
    >
      {router ? <LeaveGuard busy={busy} /> : null}
      <form onSubmit={submit} className="space-y-3">
        {check.isPending ? (
          <p role="status" className="text-muted-foreground">
            {t('expiry.replace.checking')}
          </p>
        ) : null}
        {check.isError && !stored ? (
          <Alert variant="danger">
            <p>{t('expiry.replace.checkFailed')}</p>
            <p className="break-words text-xs">{check.error.message}</p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="mt-1 justify-self-start"
              onClick={() => void check.refetch()}
            >
              {t('expiry.replace.checkAgain')}
            </Button>
          </Alert>
        ) : null}
        {check.data?.refusal && !saved ? (
          <Alert variant="warning">
            <p>{refusalText(check.data.refusal)}</p>
            <Link
              to="/apps/$name/environment"
              params={{ name: appName }}
              className="underline"
            >
              {t('expiry.replace.openApp', { app: appName })}
            </Link>
          </Alert>
        ) : null}
        {plan?.buildTime ? (
          <Alert variant="warning">
            {t('expiry.replace.buildTimeNote', { app: appName })}
          </Alert>
        ) : null}
        {plan?.suspended ? (
          <Alert variant="warning">
            {t('expiry.replace.stoppedNote', { app: appName })}
          </Alert>
        ) : null}

        {showForm ? (
          <div className="space-y-1.5">
            <Label htmlFor={valueId}>
              {t('expiry.replace.newValue', { key: secretKey })}
            </Label>
            <Input
              id={valueId}
              type="password"
              value={value}
              autoComplete="new-password"
              spellCheck={false}
              className="font-mono"
              onChange={(e) => {
                setValue(e.target.value)
              }}
            />
          </div>
        ) : null}
        {showForm || (dateFailed && !busy) ? (
          <div className="flex flex-wrap items-end gap-3">
            <div className="space-y-1.5">
              <Label htmlFor={dateId}>{t('expiry.replace.newDate')}</Label>
              <Input
                id={dateId}
                type="date"
                className="w-40"
                min={minExpiryDate(now)}
                value={date}
                disabled={never}
                onChange={(e) => {
                  setDate(e.target.value)
                }}
              />
            </div>
            <label className="flex items-center gap-2 pb-2 text-sm">
              <Checkbox
                checked={never}
                onCheckedChange={(checked) => {
                  setNever(checked)
                }}
              />
              {t('expiry.replace.never')}
            </label>
          </div>
        ) : null}
        {showForm && plan?.locked ? (
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={unlock}
              onCheckedChange={(checked) => {
                setUnlock(checked)
              }}
            />
            {t('expiry.replace.locked', { key: secretKey })}
          </label>
        ) : null}

        {steps.save ? (
          <ol aria-live="polite" className="flex flex-wrap gap-x-4 gap-y-1">
            {STEPS.map((step) => (
              <li key={step} className="flex items-center gap-1.5">
                <span aria-hidden="true">
                  {STEP_ICON[steps[step] ?? 'waiting']}
                </span>
                <span>{t(`expiry.replace.step.${step}`)}</span>
                <span className="text-xs text-muted-foreground">
                  {t(`expiry.replace.state.${steps[step] ?? 'waiting'}`)}
                </span>
              </li>
            ))}
          </ol>
        ) : null}

        {saved && !busy ? (
          <Alert
            variant={
              stored && !dateFailed
                ? 'success'
                : stored || saved.outcome === 'save_unclear'
                  ? 'warning'
                  : 'danger'
            }
          >
            <p>
              {saved.refusal
                ? refusalText(saved.refusal)
                : t(`expiry.replace.result.${resultKey(saved, dated)}`, {
                    key: secretKey,
                  })}
            </p>
            {saved.readBack ? (
              <p>{t(`expiry.replace.readBack.${saved.readBack}`)}</p>
            ) : null}
            <EnvOverrideWarnings warnings={saved.warnings} />
          </Alert>
        ) : null}
        {restarted && !busy ? (
          <Alert
            variant={
              restarted.outcome === 'restarted'
                ? 'success'
                : stateOf(restarted.outcome) === 'unclear'
                  ? 'warning'
                  : 'danger'
            }
          >
            {t(`expiry.replace.restart.${restarted.outcome}`, {
              app: appName,
              key: secretKey,
            })}
          </Alert>
        ) : null}
        {details.length > 0 && !busy ? (
          <p className="break-words text-xs text-muted-foreground">
            {details.join(' ')}
          </p>
        ) : null}

        {canRestart && !busy ? (
          <div role="status" className="space-y-1 text-muted-foreground">
            {!waiting || waiting.unnamed ? (
              <p>{t('expiry.replace.waitingUnknown', { app: appName })}</p>
            ) : null}
            {waiting && waiting.keys.length > 0 ? (
              <p>
                {t('expiry.replace.waitingKeys', {
                  keys: waiting.keys.join(', '),
                })}
              </p>
            ) : null}
            {waiting?.redeploy ? (
              <p>{t('expiry.replace.waitingRedeploy')}</p>
            ) : null}
            {waitingChanged ? (
              <p>{t('expiry.replace.waitingChanged')}</p>
            ) : null}
          </div>
        ) : null}

        <ModalFooter status={busy ? t('expiry.replace.running') : null}>
          <Button type="button" variant="ghost" disabled={busy} onClick={close}>
            {t(stored ? 'expiry.replace.done' : 'expiry.replace.close')}
          </Button>
          {dateFailed && !busy ? (
            <Button
              type="button"
              variant="outline"
              disabled={!dateReady}
              onClick={() => void retryDate()}
            >
              {t('expiry.replace.setDate')}
            </Button>
          ) : null}
          {restarted?.deployId && !busy ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                const id = restarted.deployId
                if (id) void restart(() => followRestart(appName, id))
              }}
            >
              {t('expiry.replace.checkAgain')}
            </Button>
          ) : null}
          {canRestart && !busy ? (
            <Button type="button" onClick={() => void confirmRestart()}>
              {t('expiry.replace.restartNow', { app: appName })}
            </Button>
          ) : null}
          {showForm ? (
            <Button type="submit" disabled={!ready}>
              {t('expiry.replace.submit')}
            </Button>
          ) : null}
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: a5f0a43487ca
