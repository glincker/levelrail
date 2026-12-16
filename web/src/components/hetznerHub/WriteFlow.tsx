import type { ReactNode } from 'react'
import { Badge } from '@/components/ui/badge'
import { HubWriteFlow } from '@/components/hubWrite/HubWriteFlow'
import {
  useApplyHetznerWrite,
  useHetznerAction,
  type ApplyVars,
  type HetznerPlan,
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

// Hetzner binding of the shared dry run then confirm flow.
export function WriteFlow({ apply, ...rest }: Readonly<WriteFlowProps>) {
  const t = useHetznerT()
  const write = useApplyHetznerWrite()
  return (
    <HubWriteFlow
      {...rest}
      t={t}
      provider="hetzner"
      execute={(typed) => write.mutateAsync(apply(typed))}
      progress={(id) => <ActionProgress id={id} />}
    />
  )
}

// ref: 673f9da113b2

// ref: 2952f97aed5e
