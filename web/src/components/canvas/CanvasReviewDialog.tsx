import { useState } from 'react'
import { type UntypedT, useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { IacPlanView, IacResultView } from '../IacPlanView'
import { IacIssuesError, type IacPlan } from '../../queries/iac'
import type { ApiError } from '../../lib/apiError'
import type {
  CanvasOutcome,
  PlanGuardError,
  RemovalPreview,
} from '../../hooks/useCanvasReview'
import type { ConnectionStep, ResolvedSteps } from '../../lib/canvasDraft'

export interface CanvasReviewDialogProps {
  open: boolean
  hasServerPlan: boolean
  plan: IacPlan | null
  planning: boolean
  planError: ApiError | null
  applyError: ApiError | null
  guardError: PlanGuardError | null
  removals: RemovalPreview[]
  applying: boolean
  outcome: CanvasOutcome | null
  resolved: ResolvedSteps
  lookupsLoading: boolean
  onClose: () => void
  onRetry: () => void
  onApply: () => void
}

export function CanvasReviewDialog(props: CanvasReviewDialogProps) {
  const t = useUntypedNamespaceT('canvas')
  const {
    open,
    hasServerPlan,
    plan,
    planning,
    planError,
    applyError,
    guardError,
    removals,
    applying,
    outcome,
    resolved,
    lookupsLoading,
    onClose: close,
    onRetry,
    onApply,
  } = props
  const [typed, setTyped] = useState<Record<string, string>>({})
  const onClose = () => {
    setTyped({})
    close()
  }
  const confirmed = removals.every(
    (r) => !r.hasData || typed[r.step.name] === r.step.name,
  )
  const removalsLoading = removals.some((r) => r.loading)

  const serverPending = plan
    ? plan.summary.create + plan.summary.update + plan.summary.delete > 0
    : false
  const nothing =
    !planError &&
    !planning &&
    !serverPending &&
    resolved.steps.length === 0 &&
    removals.length === 0
  const canApply =
    !planning &&
    !planError &&
    !applying &&
    !lookupsLoading &&
    !removalsLoading &&
    confirmed &&
    !guardError &&
    (!hasServerPlan || (plan !== null && plan.summary.error === 0)) &&
    (serverPending || resolved.steps.length > 0 || removals.length > 0)

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => !next && onClose()}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('review.title')}</DialogTitle>
          <DialogDescription>
            {outcome ? t('review.descriptionApplied') : t('review.description')}
          </DialogDescription>
        </ModalHeader>

        {planning ? (
          <div role="status" aria-live="polite" className="space-y-2">
            <p className="text-sm text-muted-foreground">
              {t('review.planning')}
            </p>
            <Skeleton className="h-16 w-full" />
          </div>
        ) : null}

        {planError ? (
          <Alert variant="destructive">
            <AlertDescription className="space-y-2">
              <p className="font-medium">{t('review.planError.title')}</p>
              {planError instanceof IacIssuesError ? (
                <>
                  <ul className="list-disc space-y-1 pl-5">
                    {planError.issues.map((i) => (
                      <li key={`${i.file ?? ''}:${i.line}:${i.message}`}>
                        {i.file ? `${i.file}:${i.line} ` : ''}
                        {i.message}
                      </li>
                    ))}
                  </ul>
                  <p>{t('review.planError.issuesNext')}</p>
                </>
              ) : (
                <>
                  <p>{planError.message}</p>
                  <p>{t('review.planError.generic')}</p>
                </>
              )}
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={onRetry}
              >
                {t('review.planError.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}

        {plan && !outcome ? (
          <section aria-labelledby="canvas-plan-heading" className="space-y-2">
            <h3 id="canvas-plan-heading" className="text-sm font-medium">
              {t('review.serverChanges')}
            </h3>
            <IacPlanView plan={plan} />
          </section>
        ) : null}

        {!outcome &&
        !planError &&
        (resolved.steps.length > 0 || lookupsLoading) ? (
          <section aria-labelledby="canvas-steps-heading" className="space-y-2">
            <h3 id="canvas-steps-heading" className="text-sm font-medium">
              {t('review.steps.title')}
            </h3>
            <p className="text-xs text-muted-foreground">
              {t('review.steps.note')}
            </p>
            {lookupsLoading ? (
              <p role="status" className="text-sm text-muted-foreground">
                {t('review.steps.loading')}
              </p>
            ) : (
              <ul className="space-y-1 text-sm">
                {resolved.steps.map((s) => (
                  <li
                    key={stepKey(s)}
                    className={s.kind === 'restart' ? TONE.warning.text : ''}
                  >
                    {stepText(t, s)}
                  </li>
                ))}
              </ul>
            )}
          </section>
        ) : null}

        {!outcome && resolved.unsupported.length > 0 ? (
          <Alert>
            <AlertDescription>
              <ul className="space-y-1">
                {resolved.unsupported.map((u) => (
                  <li key={`${u.app}:${u.database}`}>
                    {t('review.steps.unsupported', u)}
                  </li>
                ))}
              </ul>
            </AlertDescription>
          </Alert>
        ) : null}

        {!outcome && removals.length > 0 ? (
          <section
            aria-labelledby="canvas-removals-heading"
            className={cn(
              'space-y-2 rounded-lg border p-3',
              TONE.warning.border,
              TONE.warning.soft,
            )}
          >
            <h3
              id="canvas-removals-heading"
              className={cn('text-sm font-medium', TONE.warning.text)}
            >
              {t('review.removals.title')}
            </h3>
            <p className="text-xs text-muted-foreground">
              {t('review.removals.note')}
            </p>
            <ul className="space-y-2 text-sm">
              {removals.map((r) => (
                <li
                  key={`${r.step.kind}:${r.step.name}`}
                  className="flex flex-wrap items-center gap-x-3 gap-y-1"
                >
                  <span className={cn('font-medium', TONE.warning.text)}>
                    {t(`review.removals.${r.step.kind}`, { name: r.step.name })}
                  </span>
                  {r.volumes > 0 || r.domains > 0 ? (
                    <span className="text-xs text-muted-foreground">
                      {t('review.removals.impact', {
                        volumes: r.volumes,
                        domains: r.domains,
                      })}
                    </span>
                  ) : null}
                  {r.hasData ? (
                    <span className="ml-auto flex items-center gap-2">
                      <Label
                        htmlFor={`canvas-rm-${r.step.name}`}
                        className="text-xs"
                      >
                        {t('review.removals.type', { name: r.step.name })}
                      </Label>
                      <Input
                        id={`canvas-rm-${r.step.name}`}
                        value={typed[r.step.name] ?? ''}
                        autoComplete="off"
                        spellCheck={false}
                        className="h-8 w-40 font-mono"
                        onChange={(e) =>
                          setTyped((cur) => ({
                            ...cur,
                            [r.step.name]: e.target.value,
                          }))
                        }
                      />
                    </span>
                  ) : null}
                </li>
              ))}
            </ul>
            <p className="text-xs text-muted-foreground">
              {t('review.removals.dataKept')}
            </p>
          </section>
        ) : null}

        {guardError ? (
          <Alert variant="destructive">
            <AlertDescription>
              <p className="font-medium">{t('review.guard.title')}</p>
              <p>
                {t('review.guard.body', { items: guardError.items.join(', ') })}
              </p>
            </AlertDescription>
          </Alert>
        ) : null}

        {nothing && !outcome ? (
          <p className="text-sm text-muted-foreground">{t('review.nothing')}</p>
        ) : null}

        {applyError && !outcome ? (
          <Alert variant="destructive">
            <AlertDescription>
              <p>{applyError.message}</p>
              <p>{t('review.planError.generic')}</p>
            </AlertDescription>
          </Alert>
        ) : null}

        {outcome ? (
          <section aria-live="polite" className="space-y-3">
            <h3 className="text-sm font-medium">
              {outcome.ok
                ? t('review.applied.title')
                : t('review.applied.failed')}
            </h3>
            {!outcome.ok ? (
              <p className="text-sm text-muted-foreground">
                {t('review.applied.failedNext')}
              </p>
            ) : null}
            {outcome.iac ? (
              <IacResultView results={outcome.iac.results} />
            ) : null}
            {outcome.removals.length > 0 ? (
              <ul className="space-y-1 text-sm">
                {outcome.removals.map((r) => (
                  <li
                    key={`${r.step.kind}:${r.step.name}`}
                    className={TONE.warning.text}
                  >
                    {t(`review.removals.${r.step.kind}`, { name: r.step.name })}
                    : {statusText(t, r.status, r.error)}
                  </li>
                ))}
              </ul>
            ) : null}
            {outcome.steps.length > 0 ? (
              <ul className="space-y-1 text-sm">
                {outcome.steps.map((r) => (
                  <li
                    key={stepKey(r.step)}
                    className={r.status === 'pending' ? TONE.warning.text : ''}
                  >
                    {stepText(t, r.step)}: {statusText(t, r.status, r.error)}
                  </li>
                ))}
              </ul>
            ) : null}
          </section>
        ) : null}

        <ModalFooter>
          {outcome?.ok ? (
            <Button type="button" onClick={onClose}>
              {t('review.applied.done')}
            </Button>
          ) : (
            <>
              <Button type="button" variant="outline" onClick={onClose}>
                {t('review.back')}
              </Button>
              {outcome ? null : (
                <Button type="button" disabled={!canApply} onClick={onApply}>
                  {applying ? t('review.applying') : t('review.apply')}
                </Button>
              )}
            </>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

function statusText(
  t: UntypedT,
  status: 'applied' | 'failed' | 'skipped' | 'pending',
  error: string | undefined,
): string {
  if (status === 'failed') {
    return t('review.stepStatus.failed', { error: error ?? '' })
  }
  if (status === 'pending') return t('review.stepStatus.pending')
  return status === 'applied'
    ? t('review.stepStatus.applied')
    : t('review.stepStatus.skipped')
}

function stepKey(s: ConnectionStep): string {
  if (s.kind === 'template') return `template:${s.name}`
  if (s.kind === 'service-ref') return `ref:${s.app}:${s.envVar}`
  if (s.kind === 'domain') return `domain:${s.host}`
  if (s.kind === 'restart' || s.kind === 'redeploy') return `${s.kind}:${s.app}`
  return `${s.kind}:${s.app}:${s.database}:${s.envVar}`
}

function stepText(t: UntypedT, s: ConnectionStep): string {
  if (s.kind === 'template') return t('review.steps.template', s)
  if (s.kind === 'service-ref') return t('review.steps.serviceRef', s)
  if (s.kind === 'domain') {
    return s.fromApp
      ? t('review.steps.domainMove', s)
      : t('review.steps.domain', s)
  }
  if (s.kind === 'restart') return t('review.steps.restart', s)
  if (s.kind === 'redeploy') return t('review.steps.redeploy', s)
  if (s.kind === 'disconnect') return t('review.steps.disconnect', s)
  return s.envVar
    ? t('review.steps.connect', s)
    : t('review.steps.connectAuto', s)
}
