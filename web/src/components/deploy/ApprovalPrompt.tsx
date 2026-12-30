import { ApprovalRemoves } from '../apps/ApprovalRemoves'
import { HeldStateNote } from './HeldStateNote'
import { useEffect, useRef, useState } from 'react'
import { useRouter, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useApproveDeployApproval,
  useDeployApproval,
  useRejectDeployApproval,
} from '../../queries/deployApprovals'
import { canDecideApproval } from '../../lib/deployApprovalStatus'
import { unpinnedImage } from '../../lib/imageDigest'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { ApprovalComposeChange } from './ApprovalComposeChange'
import { StepUpDialog } from '../env/StepUpDialog'
import type { DeployApprovalResource } from '../../types/deployApproval'

/** Confirm step behind a push notification; nothing is decided until the click. */
export function ApprovalPrompt() {
  const router = useRouter()
  const search = useRouterState({ select: (s) => s.location.searchStr })
  const params = new URLSearchParams(search)
  const id = params.get('approval')
  return id ? (
    <ApprovalConfirm
      key={id}
      id={id}
      intent={params.get('decide')}
      onClose={() => {
        router.history.replace(router.state.location.pathname)
      }}
    />
  ) : null
}

function changeKey(action: DeployApprovalResource['action']): string {
  return `approvalPrompt.change.${action}`
}

export function ApprovalConfirm({
  id,
  intent,
  onClose,
}: Readonly<{ id: string; intent: string | null; onClose: () => void }>) {
  const { t } = useTranslation('deploys')
  const { t: tLifecycle } = useTranslation('lifecycle')
  const query = useDeployApproval(id)
  const approve = useApproveDeployApproval()
  const reject = useRejectDeployApproval()
  const [result, setResult] = useState<string | null>(null)
  const resultRef = useRef<HTMLParagraphElement>(null)
  const approval = query.data
  const open = approval ? canDecideApproval(approval.status) : false
  const busy = approve.isPending || reject.isPending

  const gate = useStepUpGate((err) => {
    const message = err instanceof Error ? err.message : String(err)
    toast.add({
      title: t('approvalBanner.approveError'),
      description: message,
      type: 'error',
    })
  })

  // Focus moves to the outcome so a screen reader announces it and keyboard users stay oriented.
  useEffect(() => {
    if (result) resultRef.current?.focus()
  }, [result])

  const doApprove = async () => {
    const res = await approve.mutateAsync(approval ?? { id })
    const done = res.approval
    setResult(
      done.status === 'pending'
        ? t('approvalBanner.recorded', {
            received: done.approvals_received ?? 0,
            required: done.approvals_required ?? 0,
          })
        : done.action === 'delete_app'
          ? tLifecycle('removal.approvedDelete', { app: done.service_name })
          : t('approvalBanner.approved', {
              app: done.service_name,
              image: done.image,
            }),
    )
  }

  const doReject = async () => {
    await reject.mutateAsync({ id })
    setResult(t('approvalBanner.rejected'))
  }

  // The server may demand a fresh step-up; the gate asks inline and retries once.
  const decide = (run: () => Promise<void>) => {
    if (!approval) return
    void gate.guard({ action: 'manage', app: approval.service_name }, run)
  }

  let message: string
  if (result) message = result
  else if (query.isPending) message = t('approvalPrompt.checking')
  else if (!approval) message = t('approvalPrompt.loadError')
  else if (!open) message = t('approvalPrompt.decided')
  else message = t('approvalPrompt.body', { name: approval.requested_by_name })

  const rejectFirst = intent === 'reject'

  return (
    <section
      aria-labelledby="approval-prompt-title"
      className="space-y-4 rounded-lg border bg-card p-4"
    >
      <h2 id="approval-prompt-title" className="text-sm font-medium">
        {t(
          approval
            ? `approvalPrompt.titleByAction.${approval.action}`
            : 'approvalPrompt.title',
        )}
      </h2>
      {approval ? (
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
          <dt className="text-muted-foreground">{t('approvalPrompt.app')}</dt>
          <dd className="font-medium break-all">{approval.service_name}</dd>
          <dt className="text-muted-foreground">
            {t('approvalPrompt.environment')}
          </dt>
          <dd className="break-all">{approval.environment_id}</dd>
          <dt className="text-muted-foreground">
            {t('approvalPrompt.askedBy')}
          </dt>
          <dd className="break-all">{approval.requested_by_name}</dd>
          <dt className="text-muted-foreground">
            {t('approvalPrompt.changes')}
          </dt>
          <dd className="font-mono break-all">
            {t(changeKey(approval.action), {
              image: unpinnedImage(approval.image),
            })}
            <ApprovalRemoves approval={approval} />
            <ApprovalComposeChange approval={approval} />
          </dd>
        </dl>
      ) : null}
      {approval ? <HeldStateNote approval={approval} /> : null}
      <p
        ref={resultRef}
        tabIndex={-1}
        role="status"
        aria-live="polite"
        className="text-sm text-muted-foreground outline-none focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring)"
      >
        {message}
      </p>
      {approval && open && !result ? (
        <div className="grid grid-cols-2 gap-3">
          <Button
            className={`h-11 min-h-11 text-base ${rejectFirst ? 'order-first' : ''}`}
            variant={rejectFirst ? 'destructive' : 'outline'}
            disabled={busy}
            onClick={() => {
              decide(doReject)
            }}
          >
            {t('approvalBanner.reject')}
          </Button>
          <Button
            className="h-11 min-h-11 text-base"
            variant={rejectFirst ? 'outline' : 'default'}
            disabled={busy}
            onClick={() => {
              decide(doApprove)
            }}
          >
            {t('approvalBanner.approve')}
          </Button>
        </div>
      ) : null}
      <Button className="h-11 min-h-11" variant="ghost" onClick={onClose}>
        {t(
          result
            ? 'approvalPrompt.done'
            : open
              ? 'approvalPrompt.later'
              : 'approvalPrompt.close',
        )}
      </Button>
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        description={t('approvalPrompt.stepUpReason', {
          app: gate.pending?.scope.app ?? '',
        })}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </section>
  )
}
