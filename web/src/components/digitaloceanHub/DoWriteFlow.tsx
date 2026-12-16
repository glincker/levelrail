import type { ReactNode } from 'react'
import { Badge } from '@/components/ui/badge'
import { HubWriteFlow, type HubPlan } from '@/components/hubWrite/HubWriteFlow'
import {
  planDoWrite,
  useApplyDoWrite,
  useDoAction,
  type DoWriteReq,
} from '@/queries/digitaloceanHub'
import { useDoT } from './doFormat'

function ActionProgress({ id }: Readonly<{ id: string }>) {
  const t = useDoT()
  const a = useDoAction(id).data
  const failed = a?.status === 'errored'
  const done = a?.status === 'completed'
  return (
    <div className="grid gap-1" aria-live="polite">
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className="font-mono">{a?.type ?? id}</span>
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
        {...(done ? { value: 100 } : {})}
        aria-label={t('progress.label')}
      />
    </div>
  )
}

export interface DoWriteFlowProps {
  req: DoWriteReq
  applyLabel: string
  destructive?: boolean
  confirmName?: string
  diff: (plan: HubPlan) => ReactNode
  onClose: () => void
  /** Sees a failed apply before the flow shows its message. */
  onWriteError?: (error: unknown) => void
}

// DigitalOcean binding of the shared dry run then confirm flow.
export function DoWriteFlow({
  req,
  onWriteError,
  ...rest
}: Readonly<DoWriteFlowProps>) {
  const t = useDoT()
  const write = useApplyDoWrite()
  return (
    <HubWriteFlow
      {...rest}
      t={t}
      provider="digitalocean"
      planKey={`${req.method}:${req.path}:${JSON.stringify(req.body ?? {})}`}
      plan={() => planDoWrite(req)}
      execute={() =>
        write.mutateAsync(req).catch((e: unknown) => {
          onWriteError?.(e)
          throw e
        })
      }
      progress={(id) => <ActionProgress id={id} />}
    />
  )
}

// ref: 7eb43cc1e9bb
