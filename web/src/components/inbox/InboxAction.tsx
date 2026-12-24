import { ApprovalRemoves } from '../apps/ApprovalRemoves'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import type { InboxAction as Action } from '../../lib/inboxEntries'
import {
  useApproveDeployApproval,
  useDeployApproval,
  useRejectDeployApproval,
} from '../../queries/deployApprovals'
import { useTriggerDeploy } from '../../queries/deploys'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { StepUpDialog } from '../env/StepUpDialog'
import { SignInDecision } from './SignInDecision'

export function InboxAction({
  action,
  onDone,
}: {
  action: Action
  onDone: () => void
}) {
  switch (action.type) {
    case 'deployApproval':
      return <ApprovalAction id={action.approvalId} onDone={onDone} />
    case 'signIn':
      return <SignInDecision id={action.approvalId} onDone={onDone} />
    case 'retryDeploy':
      return (
        <RetryAction app={action.app} image={action.image} onDone={onDone} />
      )
    case 'link':
      return <LinkAction to={action.to} />
  }
}

function LinkAction({ to }: { to: string }) {
  const { t } = useTranslation('inbox')
  return (
    <Button size="sm" render={<Link to={to} />} nativeButton={false}>
      {t('page.fix')}
    </Button>
  )
}

function ApprovalAction({ id, onDone }: { id: string; onDone: () => void }) {
  const { t } = useTranslation('inbox')
  const approval = useDeployApproval(id)
  const approve = useApproveDeployApproval()
  const reject = useRejectDeployApproval()
  const busy = approve.isPending || reject.isPending
  const gate = useStepUpGate(() => {
    toast.add({ title: t('page.actionError'), type: 'error' })
  })
  // The server asks for a fresh step-up scoped to the approval's app.
  const decide = (run: () => Promise<unknown>) => {
    const app = approval.data?.service_name
    if (!app) return
    void gate.guard({ action: 'manage', app }, async () => {
      await run()
      onDone()
    })
  }
  return (
    <div className="flex flex-wrap items-center gap-2">
      <ApprovalRemoves approval={approval.data} named />
      <Button
        size="sm"
        disabled={busy || !approval.data}
        onClick={() => {
          decide(() => approve.mutateAsync(id))
        }}
      >
        {t('page.approve')}
      </Button>
      <Button
        size="sm"
        variant="outline"
        disabled={busy || !approval.data}
        onClick={() => {
          decide(() => reject.mutateAsync({ id }))
        }}
      >
        {t('page.deny')}
      </Button>
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        description={t('page.stepUpReason', {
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

function RetryAction({
  app,
  image,
  onDone,
}: {
  app: string
  image: string
  onDone: () => void
}) {
  const { t } = useTranslation('inbox')
  const trigger = useTriggerDeploy(app)
  return (
    <Button
      size="sm"
      disabled={trigger.isPending}
      onClick={() => {
        trigger.mutate(
          { image },
          {
            onSuccess: () => {
              toast.add({
                title: t('page.retryStarted', { app }),
                type: 'success',
              })
              onDone()
            },
            onError: () => {
              toast.add({ title: t('page.actionError'), type: 'error' })
            },
          },
        )
      }}
    >
      {t('page.retry')}
    </Button>
  )
}
