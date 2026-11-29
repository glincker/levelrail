import { lazy, Suspense, useState } from 'react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  ClockGlassIcon,
  RefreshCwGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { certExpiryDate } from '../../lib/certStatus'
import {
  allStepsDone,
  longestTtl,
  readinessSteps,
  routeProblem,
  type ReadinessStep,
  ttlLabel,
  type ReadinessInput,
  type StepState,
} from './domainReadiness'
import { useRecheckCountdown } from './useRecheckCountdown'
import type { DnsSource } from '../../queries/domainCheck'
import type { ProxyDomain } from '../../queries/proxyIntegration'

const DomainDiagnoseDialog = lazy(() =>
  import('./DomainDiagnoseDialog').then((m) => ({
    default: m.DomainDiagnoseDialog,
  })),
)

function StepIcon({ state }: { state: StepState }) {
  if (state === 'done')
    return (
      <CircleCheckGlassIcon
        className="size-5 text-tone-success"
        aria-hidden="true"
      />
    )
  if (state === 'blocked')
    return (
      <CircleAlertGlassIcon
        className="size-5 text-destructive"
        aria-hidden="true"
      />
    )
  return (
    <ClockGlassIcon
      className={cn(
        'size-5 text-muted-foreground',
        state === 'progress' && 'text-tone-warning',
      )}
      aria-hidden="true"
    />
  )
}

type ViewStep = { id: string; label: string; state: StepState; say: string }

// The merged sequence adds "requested" between DNS and issued so the page shows one timeline.
function viewSteps(
  steps: ReadinessStep[],
  merged: boolean,
  expiresAt: string | undefined,
  t: TFunction<'domains'>,
): ViewStep[] {
  const say = (s: ReadinessStep) => t(`readiness.say.${s.id}.${s.state}`)
  const base = steps.map((s) => ({
    id: s.id,
    label: t(`readiness.step.${s.id}`),
    state: s.state,
    say: say(s),
  }))
  if (!merged) return base
  const [dns, cert, site] = base
  const issued = steps[1]
  if (!dns || !cert || !site || !issued) return base
  const requested = issued.state !== 'waiting'
  // The expiry only appears once a certificate really exists.
  const date =
    issued.state === 'done' && expiresAt ? certExpiryDate(expiresAt) : ''
  return [
    dns,
    {
      id: 'requested',
      label: t('detail.timeline.requested'),
      state: requested ? 'done' : 'waiting',
      say: requested ? t('detail.timeline.done') : t('detail.timeline.todo'),
    },
    date ? { ...cert, say: t('readiness.expiresOn', { date }) } : cert,
    site,
  ]
}

// Plain steps with one sentence each, one Check now and a visible auto recheck.
export function DomainReadinessSteps({
  domain,
  input,
  authoritative,
  localStale,
  checkedAt,
  isFetching,
  onRefetch,
  proxyRow,
  showControls = true,
  merged = false,
  expiresAt,
}: {
  domain: string
  input: ReadinessInput
  authoritative?: DnsSource[]
  localStale?: boolean
  checkedAt?: string
  isFetching: boolean
  onRefetch: () => void
  proxyRow?: ProxyDomain
  // The domain page runs its own header countdown and Check now.
  showControls?: boolean
  // The domain page shows certificate progress here too, instead of a second timeline.
  merged?: boolean
  expiresAt?: string
}) {
  const { t } = useTranslation('domains')
  const [diagnosing, setDiagnosing] = useState(false)
  const steps = readinessSteps(input)
  const done = allStepsDone(steps)
  const left = useRecheckCountdown({
    active: showControls && !done && !isFetching,
    resetKey: checkedAt,
    onFire: onRefetch,
  })
  const ttl = longestTtl(authoritative)
  const ttlText = ttl
    ? t('readiness.ttl', {
        time: t(`readiness.unit.${ttlLabel(ttl).unit}`, {
          count: ttlLabel(ttl).count,
        }),
      })
    : ''
  const problem = routeProblem(proxyRow, input.route)
  const view = viewSteps(steps, merged, expiresAt, t)
  return (
    <div
      className={cn('mt-2 space-y-2', merged ? 'text-sm' : 'text-xs')}
      data-testid="readiness-steps"
    >
      <ol
        className={cn(
          'grid gap-1.5',
          merged ? 'sm:grid-cols-2 xl:grid-cols-4' : 'sm:grid-cols-3',
        )}
        aria-label={t('readiness.title')}
      >
        {view.map((s, i) => (
          <li
            key={s.id}
            className="flex items-start gap-2 rounded-md border border-border bg-background p-2"
          >
            <StepIcon state={s.state} />
            <span className="min-w-0">
              <span className="block font-medium text-foreground">
                {i + 1}. {s.label}
              </span>
              <span
                className={cn(
                  'block',
                  merged ? 'text-foreground/80' : 'text-muted-foreground',
                )}
              >
                {s.say}
              </span>
            </span>
          </li>
        ))}
      </ol>
      <div aria-live="polite" className="space-y-1">
        {localStale && steps[0]?.state === 'done' ? (
          <p className="text-muted-foreground">{t('readiness.localLag')}</p>
        ) : null}
        {steps[0]?.state !== 'done' && ttlText ? (
          <p className="text-muted-foreground">{ttlText}</p>
        ) : null}
        {steps[1]?.state === 'progress' ? (
          <p className="text-foreground">{t('readiness.issuing')}</p>
        ) : null}
        {steps[1]?.state === 'blocked' ? (
          <p className="text-destructive">{t('readiness.issueFailed')}</p>
        ) : null}
        {problem ? (
          <p className="text-foreground">{t(`readiness.route.${problem}`)}</p>
        ) : null}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {showControls ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={onRefetch}
            disabled={isFetching}
          >
            <RefreshCwGlassIcon
              className={
                isFetching
                  ? 'size-5 animate-spin motion-reduce:animate-none'
                  : 'size-5'
              }
              aria-hidden="true"
            />
            {isFetching ? t('dnsCheck.checking') : t('readiness.checkNow')}
          </Button>
        ) : null}
        {problem ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              setDiagnosing(true)
            }}
          >
            {t('readiness.diagnose')}
          </Button>
        ) : null}
        {showControls ? (
          <span className="text-muted-foreground" aria-live="polite">
            {done
              ? t('readiness.allDone')
              : isFetching
                ? ''
                : t('readiness.countdown', { seconds: left })}
          </span>
        ) : null}
      </div>
      {diagnosing ? (
        <Suspense fallback={null}>
          <DomainDiagnoseDialog
            domain={domain}
            onClose={() => {
              setDiagnosing(false)
            }}
          />
        </Suspense>
      ) : null}
    </div>
  )
}
