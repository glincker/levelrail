import { Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { GitForkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { InfoTip, SkeletonLine } from '@/components/kit'
import { toast } from '@/components/ui/toast'
import { useNodeFullToast } from '../hooks/useNodeFullToast'
import {
  defaultCanaryService,
  useCanary,
  useCanaryActions,
  type CanaryStartBody,
} from '../queries/canary'
import { CanaryOutcomeNotice, CanaryProgressPanel } from './CanaryProgressPanel'
import { CanaryServicePicker } from './CanaryServicePicker'

const DEFAULT_WEIGHT = 10
const SHORT_SHA = 7
const QUICK_WEIGHTS = [5, DEFAULT_WEIGHT, 25]
const QUICK_STAGES = '10,25,50,100'

interface StagedForm {
  stages: string
  interval: string
  maxErrorPoints: string
  maxP95Ratio: string
}

type CanarySource = Pick<CanaryStartBody, 'image' | 'ref'>

type Problem = 'share' | 'setShare' | 'stages' | 'maxError' | 'maxP95'

const stageParts = (stages: string) =>
  stages
    .split(',')
    .map((part) => part.trim())
    .filter(Boolean)

const isShare = (text: string, min: number) =>
  /^\d+$/.test(text.trim()) && Number(text) >= min && Number(text) <= 99

// Says what would otherwise be dropped or sent as 0; ordering is the server's check.
function startProblem(weight: string, form: StagedForm): Problem | null {
  if (form.stages.trim() === '') return isShare(weight, 1) ? null : 'share'
  const parts = stageParts(form.stages)
  if (
    parts.length === 0 ||
    !parts.every((p) => /^\d+$/.test(p) && Number(p) >= 1 && Number(p) <= 100)
  )
    return 'stages'
  const error = form.maxErrorPoints.trim()
  if (error && !(Number(error) > 0 && Number(error) <= 100)) return 'maxError'
  const p95 = form.maxP95Ratio.trim()
  if (p95 && !(Number(p95) > 1)) return 'maxP95'
  return null
}

function startBody(
  source: CanarySource,
  weight: string,
  form: StagedForm,
): CanaryStartBody {
  const stages = stageParts(form.stages).map(Number)
  if (stages.length === 0) return { ...source, weight: Number(weight) }
  const body: CanaryStartBody = { ...source, stages }
  if (form.interval.trim()) body.interval = form.interval.trim()
  if (form.maxErrorPoints.trim())
    body.max_error_rate = Number(form.maxErrorPoints) / 100
  if (form.maxP95Ratio.trim()) body.max_p95_ratio = Number(form.maxP95Ratio)
  return body
}

/** CanaryCard sends a share of traffic to a new image or commit before it replaces the running release. */
export function CanaryCard({ appName }: { appName: string }) {
  const { t } = useTranslation('deploys')
  const { data: canary } = useCanary(appName)
  const services = canary.services ?? []
  const [picked, setPicked] = useState<string | null>(null)
  const target = picked ?? defaultCanaryService(services, appName)

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <GitForkGlassIcon className="size-5 text-muted-foreground" />
          {t('canary.title')}
          <InfoTip label={t('canary.infoTipLabel')}>
            {t('canary.description')}
          </InfoTip>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {services.length > 0 ? (
          <CanaryServicePicker
            services={services}
            selected={target}
            onSelect={setPicked}
          />
        ) : null}
        <Suspense fallback={<SkeletonLine className="h-24" />}>
          <CanaryControls
            key={target}
            appName={target}
            blockedReason={services.find((s) => s.name === target)?.reason}
          />
        </Suspense>
      </CardContent>
    </Card>
  )
}

/** CanaryControls starts, follows and ends the canary of one app or service. */
function CanaryControls({
  appName,
  blockedReason,
}: {
  appName: string
  blockedReason?: string
}) {
  const { t } = useTranslation('deploys')
  const { data: canary } = useCanary(appName)
  const { start, setWeight, promote, abort } = useCanaryActions(appName)
  const fromGit = Boolean(canary.git_ref)
  // Null until edited, so the field follows the connected branch.
  const [typed, setTyped] = useState<string | null>(null)
  const source = (typed ?? canary.git_ref ?? '').trim()
  const [weight, setWeightInput] = useState(String(DEFAULT_WEIGHT))
  const [staged, setStaged] = useState<StagedForm>({
    stages: '',
    interval: '',
    maxErrorPoints: '',
    maxP95Ratio: '',
  })
  const isStaged = staged.stages.trim() !== ''
  const [problem, setProblem] = useState<Problem | null>(null)

  const nodeFullToast = useNodeFullToast()
  const busy =
    start.isPending ||
    setWeight.isPending ||
    promote.isPending ||
    abort.isPending

  function run<T>(
    mutation: { mutate: (v: T, o: object) => void },
    value: T,
    success: string,
  ) {
    mutation.mutate(value, {
      onSuccess: () => toast.add({ title: success, type: 'success' }),
      onError: (error: Error) =>
        toast.add({
          title: t('canary.toast.errorTitle'),
          description: error.message,
          type: 'error',
          ...nodeFullToast(error),
        }),
    })
  }

  return (
    <div className="space-y-3">
      {canary.active ? (
        <>
          <p className="text-sm text-foreground" role="status">
            {canary.commit_sha
              ? t('canary.runningCommit', {
                  ref: canary.ref,
                  commit: canary.commit_sha.slice(0, SHORT_SHA),
                  weight: canary.weight,
                })
              : t('canary.running', {
                  image: canary.image,
                  weight: canary.weight,
                })}
          </p>
          {canary.staged ? (
            <CanaryProgressPanel canary={canary} />
          ) : (
            <div className="flex items-end gap-2">
              <label className="space-y-1 text-xs text-muted-foreground">
                {t('canary.weightLabel')}
                <Input
                  type="number"
                  min={0}
                  max={99}
                  value={weight}
                  onChange={(e) => {
                    setWeightInput(e.target.value)
                    setProblem(null)
                  }}
                  className="w-24"
                />
              </label>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busy}
                onClick={() => {
                  if (!isShare(weight, 0)) {
                    setProblem('setShare')
                    return
                  }
                  run(setWeight, Number(weight), t('canary.toast.weightSet'))
                }}
              >
                {t('canary.setWeight')}
              </Button>
            </div>
          )}
          {problem ? (
            <p role="alert" className="text-xs text-destructive">
              {t(`canary.invalid.${problem}`)}
            </p>
          ) : null}
          <div className="flex gap-2 border-t border-border pt-3">
            <Button
              type="button"
              size="sm"
              disabled={busy}
              onClick={() =>
                run(promote, undefined, t('canary.toast.promoted'))
              }
            >
              {t('canary.promoteNow')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => run(abort, undefined, t('canary.toast.aborted'))}
            >
              {t('canary.abort')}
            </Button>
          </div>
        </>
      ) : canary.build ? (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-sm text-foreground" role="status">
            {t('canary.building', {
              ref: canary.build.ref,
              weight: canary.build.weight,
            })}
          </p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => run(abort, undefined, t('canary.toast.aborted'))}
          >
            {t('canary.abort')}
          </Button>
        </div>
      ) : blockedReason ? (
        <>
          <CanaryOutcomeNotice canary={canary} />
          <p className="text-sm text-muted-foreground" role="status">
            {t('canary.serviceBlocked', { reason: blockedReason })}
          </p>
        </>
      ) : (
        <form
          noValidate
          onChange={() => setProblem(null)}
          className="flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            const found = startProblem(weight, staged)
            setProblem(found)
            if (found) return
            run(
              start,
              startBody(
                fromGit ? { ref: source } : { image: source },
                weight,
                staged,
              ),
              fromGit
                ? t('canary.toast.buildStarted')
                : t('canary.toast.started'),
            )
          }}
        >
          <div className="w-full">
            <CanaryOutcomeNotice canary={canary} />
          </div>
          <div
            className="flex w-full flex-wrap gap-1.5"
            role="group"
            aria-label={t('canary.quickLabel')}
          >
            {QUICK_WEIGHTS.map((w) => (
              <Button
                key={w}
                type="button"
                size="xs"
                variant="outline"
                aria-pressed={!isStaged && weight === String(w)}
                onClick={() => {
                  setProblem(null)
                  setWeightInput(String(w))
                  setStaged({ ...staged, stages: '' })
                }}
              >
                {t('canary.quickShare', { weight: w })}
              </Button>
            ))}
            <Button
              type="button"
              size="xs"
              variant="outline"
              aria-pressed={staged.stages === QUICK_STAGES}
              onClick={() => {
                setProblem(null)
                setStaged({ ...staged, stages: QUICK_STAGES })
              }}
            >
              {t('canary.quickStaged', { stages: QUICK_STAGES })}
            </Button>
          </div>
          <label className="min-w-48 flex-1 space-y-1 text-xs text-muted-foreground">
            {fromGit ? t('canary.refLabel') : t('canary.imageLabel')}
            <Input
              value={typed ?? canary.git_ref ?? ''}
              onChange={(e) => setTyped(e.target.value)}
              placeholder={
                fromGit ? canary.git_ref : t('canary.imagePlaceholder')
              }
            />
          </label>
          {isStaged ? null : (
            <label className="space-y-1 text-xs text-muted-foreground">
              {t('canary.weightLabel')}
              <Input
                type="number"
                min={1}
                max={99}
                value={weight}
                onChange={(e) => setWeightInput(e.target.value)}
                className="w-24"
              />
            </label>
          )}
          <label className="space-y-1 text-xs text-muted-foreground">
            {t('canary.stagesLabel')}
            <Input
              value={staged.stages}
              onChange={(e) => setStaged({ ...staged, stages: e.target.value })}
              placeholder={t('canary.stagesPlaceholder')}
              className="w-40"
            />
          </label>
          {isStaged ? (
            <>
              <label className="space-y-1 text-xs text-muted-foreground">
                {t('canary.intervalLabel')}
                <Input
                  value={staged.interval}
                  onChange={(e) =>
                    setStaged({ ...staged, interval: e.target.value })
                  }
                  placeholder="5m"
                  className="w-20"
                />
              </label>
              <label className="space-y-1 text-xs text-muted-foreground">
                {t('canary.maxErrorLabel')}
                <Input
                  type="number"
                  min={0}
                  step={0.5}
                  value={staged.maxErrorPoints}
                  onChange={(e) =>
                    setStaged({ ...staged, maxErrorPoints: e.target.value })
                  }
                  placeholder="2"
                  className="w-24"
                />
              </label>
              <label className="space-y-1 text-xs text-muted-foreground">
                {t('canary.maxP95Label')}
                <Input
                  type="number"
                  min={1}
                  step={0.1}
                  value={staged.maxP95Ratio}
                  onChange={(e) =>
                    setStaged({ ...staged, maxP95Ratio: e.target.value })
                  }
                  placeholder="1.5"
                  className="w-24"
                />
              </label>
            </>
          ) : null}
          <Button type="submit" size="sm" disabled={busy || !source}>
            {fromGit ? t('canary.buildAndStart') : t('canary.start')}
          </Button>
          {problem ? (
            <p role="alert" className="w-full text-xs text-destructive">
              {t(`canary.invalid.${problem}`)}
            </p>
          ) : null}
          <p className="w-full text-xs text-muted-foreground">
            {isStaged
              ? t('canary.summaryStaged', { stages: staged.stages })
              : t('canary.summaryShare', { weight })}
          </p>
        </form>
      )}
    </div>
  )
}
