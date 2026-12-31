import { LoadError } from '@/components/LoadError'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { hubStepUpMessage, useHubStepUp } from '@/hooks/useHubStepUp'
import { isStepUpRequired } from '@/queries/envProtection'

export type HubT = (key: string, options?: Record<string, unknown>) => string

export interface HubPlan<TCurrent = unknown, TChange = unknown> {
  dry_run: boolean
  resource: { kind: string; id: string; name: string }
  current: TCurrent
  change: TChange
  critical: boolean
  step_up: { required: boolean; reason?: string }
}

export interface HubWriteFlowProps {
  /** Reads the plan.* keys of the hub namespace. */
  t: HubT
  /** Step-up scope and plan cache key owner, e.g. "hetzner". */
  provider: string
  /** Same key for the same request, so the dry run is not repeated needlessly. */
  planKey: string
  plan: () => Promise<HubPlan>
  /** Runs the real write; the ids it returns are polled by `progress`. */
  execute: (typed: string) => Promise<{ actions: { id: string }[] }>
  progress: (id: string) => ReactNode
  applyLabel: string
  destructive?: boolean
  /** The operator must type this before Apply enables. */
  confirmName?: string
  diff: (plan: HubPlan) => ReactNode
  onClose: () => void
}

// Always runs the dry run first, shows it, and only then offers Apply.
export function HubWriteFlow({
  t,
  provider,
  planKey,
  plan,
  execute,
  progress,
  applyLabel,
  destructive,
  confirmName,
  diff,
  onClose,
}: Readonly<HubWriteFlowProps>) {
  const { t: tc } = useTranslation('cloudflareHub')
  const [typed, setTyped] = useState('')
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  const [result, setResult] = useState<{ actions: { id: string }[] } | null>(
    null,
  )
  const preview = useQuery({
    queryKey: [provider, 'plan', planKey],
    queryFn: plan,
    retry: false,
    gcTime: 0,
    staleTime: 0,
  })
  const stepUp = useHubStepUp(provider, (e) =>
    setError(hubStepUpMessage(e, tc)),
  )
  const p = preview.data

  const run = () => {
    if (!p) return
    setError('')
    void stepUp.settle(
      async () => {
        setPending(true)
        try {
          setResult(await execute(typed))
        } catch (e) {
          // The step-up gate asks for the grant and retries this same call.
          if (isStepUpRequired(e)) throw e
          setError(hubStepUpMessage(e, tc))
        } finally {
          setPending(false)
        }
      },
      p.step_up.reason ?? '',
      p.step_up.required,
    )
  }

  if (result) {
    return (
      <section aria-label={t('plan.title')} className="grid gap-2">
        <p role="status" className="text-sm">
          {result.actions.length > 0 ? t('plan.started') : t('plan.saved')}
        </p>
        {result.actions.map((a) => (
          <div key={a.id}>{progress(a.id)}</div>
        ))}
        <div className="flex justify-end">
          <Button type="button" variant="outline" size="sm" onClick={onClose}>
            {t('plan.done')}
          </Button>
        </div>
      </section>
    )
  }

  const needsName = confirmName !== undefined
  const blocked = needsName && typed !== confirmName
  return (
    <section
      aria-label={t('plan.title')}
      className="grid gap-2 rounded-lg border border-border p-3"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-medium">{t('plan.title')}</h3>
        {p?.critical ? (
          <Badge variant="destructive">{t('plan.critical')}</Badge>
        ) : null}
      </div>
      {preview.isPending ? (
        <p className="text-xs text-muted-foreground" aria-live="polite">
          {t('plan.checking')}
        </p>
      ) : preview.isError ? (
        <LoadError
          error={preview.error}
          onRetry={() => void preview.refetch()}
        />
      ) : p ? (
        <>
          {diff(p)}
          {p.step_up.required ? (
            <p role="note" className="text-xs text-muted-foreground">
              {p.step_up.reason
                ? t('plan.stepUpReason', { reason: p.step_up.reason })
                : t('plan.stepUp')}
            </p>
          ) : null}
        </>
      ) : null}
      {p && needsName ? (
        <label className="grid gap-1 text-xs text-muted-foreground">
          {t('plan.typeName', { name: confirmName })}
          <Input
            value={typed}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => setTyped(e.target.value)}
            className="h-8 text-sm"
          />
        </label>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" size="sm" onClick={onClose}>
          {t('plan.cancel')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant={destructive ? 'destructive' : 'default'}
          disabled={!p || blocked || pending}
          onClick={run}
        >
          {pending ? t('plan.applying') : applyLabel}
        </Button>
      </div>
      {stepUp.dialog}
    </section>
  )
}

// ref: d49de67be59b
