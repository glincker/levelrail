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

/** Confirm step behind a push notification; nothing is decided until the click. */
export function ApprovalPrompt() {
  const search = useRouterState({ select: (s) => s.location.searchStr })
  const params = new URLSearchParams(search)
  const id = params.get('approval')
  return id ? (
    <ApprovalConfirm key={id} id={id} intent={params.get('decide')} />
  ) : null
}

function ApprovalConfirm({
  id,
  intent,
}: Readonly<{ id: string; intent: string | null }>) {
  const { t } = useTranslation('deploys')
  const router = useRouter()
  const query = useDeployApproval(id)
  const approve = useApproveDeployApproval()
  const reject = useRejectDeployApproval()
  const approval = query.data
  const open = approval ? canDecideApproval(approval.status) : false
  const busy = approve.isPending || reject.isPending
  const close = () => {
    router.history.replace(router.state.location.pathname)
  }

  const onError = (title: string) => (err: Error) => {
    toast.add({ title, description: err.message, type: 'error' })
  }

  let message: string
  if (query.isPending) message = t('approvalPrompt.checking')
  else if (!approval) message = t('approvalPrompt.loadError')
  else if (!open) message = t('approvalPrompt.decided')
  else message = t('approvalPrompt.body', { name: approval.requested_by_name })

  return (
    <section
      aria-labelledby="approval-prompt-title"
      className="flex flex-wrap items-center gap-3 rounded-lg border bg-card p-4"
    >
      <div className="min-w-0 flex-1 basis-64 space-y-1">
        <h2 id="approval-prompt-title" className="text-sm font-medium">
          {t('approvalPrompt.title')}
        </h2>
        {approval ? (
          <p className="font-mono text-sm break-all">
            {approval.service_name}: {unpinnedImage(approval.image)}
          </p>
        ) : null}
        <p aria-live="polite" className="text-sm text-muted-foreground">
          {message}
        </p>
      </div>
      {approval && open ? (
        <>
          <Button
            variant={intent === 'reject' ? 'destructive' : 'outline'}
            disabled={busy}
            onClick={() => {
              reject.mutate(
                { id },
                {
                  onSuccess: () => {
                    toast.add({
                      title: t('approvalBanner.rejected'),
                      type: 'success',
                    })
                    close()
                  },
                  onError: onError(t('approvalBanner.rejectError')),
                },
              )
            }}
          >
            {t('approvalBanner.reject')}
          </Button>
          <Button
            variant={intent === 'reject' ? 'outline' : 'default'}
            disabled={busy}
            onClick={() => {
              approve.mutate(id, {
                onSuccess: (res) => {
                  const done = res.approval
                  toast.add({
                    title:
                      done.status === 'pending'
                        ? t('approvalBanner.recorded', {
                            received: done.approvals_received ?? 0,
                            required: done.approvals_required ?? 0,
                          })
                        : t('approvalBanner.approved', {
                            app: done.service_name,
                            image: done.image,
                          }),
                    type: 'success',
                  })
                  close()
                },
                onError: onError(t('approvalBanner.approveError')),
              })
            }}
          >
            {t('approvalBanner.approve')}
          </Button>
        </>
      ) : null}
      <Button variant="ghost" onClick={close}>
        {t(open ? 'approvalPrompt.later' : 'approvalPrompt.close')}
      </Button>
    </section>
  )
}
