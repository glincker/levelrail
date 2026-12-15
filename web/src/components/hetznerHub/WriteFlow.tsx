import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { hubStepUpMessage, useHubStepUp } from '@/hooks/useHubStepUp'
import { isStepUpRequired } from '@/queries/envProtection'
import {
  useApplyHetznerWrite,
  useHetznerAction,
  type ApplyVars,
  type HetznerPlan,
  type HetznerWriteResult,
} from '@/queries/hetznerHub'
import { useHetznerT } from './hetznerFormat'

function ActionProgress({ id }: Readonly<{ id: string }>) {
  const t = useHetznerT()
  const q = useHetznerAction(id)
  const a = q.data
  const failed = a?.status === 'error'
  const done = a?.status === 'success'
  return (
    <div className="grid gap-1" aria-live="polite">
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className="font-mono">{a?.command ?? id}</span>
        <Badge variant={failed ? 'destructive' : done ? 'success' : 'warning'}>
          {failed
            ? t('progress.error')
            : done
              ? t('progress.success')
              : t('progress.running')}
        </Badge>
      </div>
      <progress
        className="h-1.5 w-full accent-primary"
        max={100}
        value={done ? 100 : (a?.progress ?? 0)}
        aria-label={t('progress.label')}
      />
      {failed && a?.error ? (
        <p role="alert" className="text-xs text-destructive">
          {a.error.message}
        </p>
      ) : null}
    </div>
  )
}

export interface WriteFlowProps {
  /** Same key for the same request, so the dry run is not repeated needlessly. */
  planKey: string
  plan: () => Promise<HetznerPlan>
  apply: (typed: string) => ApplyVars
  applyLabel: string
  destructive?: boolean
  /** The operator must type this before Apply enables. */
  confirmName?: string
  diff: (plan: HetznerPlan) => ReactNode
  onClose: () => void
}

// Always runs the dry run first, shows it, and only then offers Apply.
export function WriteFlow({
  planKey,
  plan,
  apply,
  applyLabel,
  destructive,
  confirmName,
  diff,
  onClose,
}: Readonly<WriteFlowProps>) {
  const t = useHetznerT()
  const { t: tc } = useTranslation('cloudflareHub')
  const [typed, setTyped] = useState('')
  const [error, setError] = useState('')
  const [result, setResult] = useState<HetznerWriteResult | null>(null)
  const write = useApplyHetznerWrite()
  const preview = useQuery({
    queryKey: ['hetzner', 'plan', planKey],
    queryFn: plan,
    retry: false,
    gcTime: 0,
    staleTime: 0,
  })
  const stepUp = useHubStepUp('hetzner', (e) =>
    setError(hubStepUpMessage(e, tc)),
  )
  const p = preview.data

  const run = () => {
    if (!p) return
    setError('')
    void stepUp.settle(
      async () => {
        try {
          setResult(await write.mutateAsync(apply(typed)))
        } catch (e) {
          // The step-up gate asks for the grant and retries this same call.
          if (isStepUpRequired(e)) throw e
          setError(hubStepUpMessage(e, tc))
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
          <ActionProgress key={a.id} id={a.id} />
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
        <p role="alert" className="text-sm text-destructive">
          {preview.error.message}
        </p>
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
          disabled={!p || blocked || write.isPending}
          onClick={run}
        >
          {write.isPending ? t('plan.applying') : applyLabel}
        </Button>
      </div>
      {stepUp.dialog}
    </section>
  )
}

// ref: 2952f97aed5e
