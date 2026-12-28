import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { StepUpDialog } from '@/components/env/StepUpDialog'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useStepUpGate } from '@/hooks/useStepUpGate'
import {
  useApproveDeployApproval,
  useRejectDeployApproval,
} from '@/queries/deployApprovals'
import { isStepUpRequired } from '@/queries/envProtection'
import type { DeployApprovalResource } from '@/types/deployApproval'

type Decision = 'approve' | 'reject'

interface RowResult {
  id: string
  app: string
  ok: boolean
  text: string
}

/** Decides the selected approvals one by one through the normal per request calls. */
export function BulkDecide({
  rows,
  onClear,
}: Readonly<{ rows: DeployApprovalResource[]; onClear: () => void }>) {
  const { t } = useTranslation('riskyApprovals')
  const { t: tDeploys } = useTranslation('deploys')
  const approve = useApproveDeployApproval()
  const reject = useRejectDeployApproval()
  const [asking, setAsking] = useState<Decision | null>(null)
  const [busy, setBusy] = useState(false)
  const [results, setResults] = useState<RowResult[]>([])
  const gate = useStepUpGate(() => {
    setBusy(false)
  })

  // Stops at a step-up refusal and resumes from that row once it is verified.
  async function decide(decision: Decision, queue: DeployApprovalResource[]) {
    setBusy(true)
    for (const [i, row] of queue.entries()) {
      let result: RowResult
      try {
        let text = t('bulk.done')
        if (decision === 'approve') {
          const { approval } = await approve.mutateAsync(row.id)
          if (approval.status === 'pending') text = t('bulk.recorded')
        } else {
          await reject.mutateAsync({ id: row.id })
        }
        result = { id: row.id, app: row.service_name, ok: true, text }
      } catch (error) {
        if (isStepUpRequired(error)) {
          gate.hold({ action: 'manage', app: row.service_name }, () =>
            decide(decision, queue.slice(i)),
          )
          setBusy(false)
          return
        }
        const text = error instanceof Error ? error.message : String(error)
        result = { id: row.id, app: row.service_name, ok: false, text }
      }
      setResults((prev) => [...prev, result])
    }
    setBusy(false)
    onClear()
  }

  return (
    <div className="space-y-2">
      {rows.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span>{t('bulk.selected', { n: rows.length })}</span>
          <Button
            size="sm"
            disabled={busy}
            onClick={() => {
              setAsking('approve')
            }}
          >
            {t('bulk.approve')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => {
              setAsking('reject')
            }}
          >
            {t('bulk.reject')}
          </Button>
          <Button size="sm" variant="ghost" disabled={busy} onClick={onClear}>
            {t('bulk.clear')}
          </Button>
        </div>
      ) : null}

      {results.length > 0 ? (
        <ul role="status" className="space-y-1 text-sm">
          {results.map((r) => (
            <li key={r.id} className={r.ok ? '' : 'text-destructive'}>
              <span className="font-medium">{r.app}</span>: {r.text}
            </li>
          ))}
        </ul>
      ) : null}

      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        title={t(
          asking === 'reject' ? 'bulk.rejectTitle' : 'bulk.approveTitle',
        )}
        description={t('bulk.body')}
        consequences={rows.map((r) => `${r.service_name}: ${r.image}`)}
        confirmLabel={t(asking === 'reject' ? 'bulk.reject' : 'bulk.approve')}
        tone={asking === 'reject' ? 'destructive' : 'default'}
        onConfirm={() => {
          const decision = asking
          setAsking(null)
          setResults([])
          if (decision) void decide(decision, rows)
        }}
      />

      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        description={tDeploys('approvalPrompt.stepUpReason', {
          app: gate.pending?.scope.app ?? '',
        })}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </div>
  )
}

// ref: 639fc5ede7ae
