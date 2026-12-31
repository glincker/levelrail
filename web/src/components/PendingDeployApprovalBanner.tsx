import { ApprovalRemoves } from './apps/ApprovalRemoves'
import { HeldStateNote } from './deploy/HeldStateNote'
import { lazy, Suspense, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { deployAttemptsQueryOptions } from '../queries/deployAttempts'
import { dismissBanner, isBannerDismissed } from '../lib/bannerDismissal'
import { CountdownGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useApproveDeployApproval,
  useDeployApprovalsOptional,
  useRejectDeployApproval,
} from '../queries/deployApprovals'
import { ApiError } from '../lib/apiError'
import { useStepUpGate } from '../hooks/useStepUpGate'
import { StepUpDialog } from './env/StepUpDialog'
import { digestOfImage, unpinnedImage } from '../lib/imageDigest'
import { PinnedDigestBadge } from './PinnedDigestBadge'
import { ApprovalComposeChange } from './deploy/ApprovalComposeChange'
import { PromoteVulnNotice } from './PromoteVulnNotice'
import { canDecideApproval } from '../lib/deployApprovalStatus'
import type { DeployApprovalResource } from '../types/deployApproval'

const SbomDiffCard = lazy(() => import('./deploy/SbomDiffCard'))

// PendingDeployApprovalBanner surfaces a blocked deploy/promote directly
// on the app it targets, not just in the /approvals queue: the
// app/deploy page is where an operator actually looks when a deploy
// they just triggered doesn't seem to be happening, so the "why" needs
// to be visible right there, not only in a separate cross-app view. One
// app can only ever have one pending request outstanding in practice
// (a second POST from the same environment lands as another row, but
// approving/rejecting the first still leaves later ones visible), so
// this renders the oldest pending request for name, if any.
//
// Approve/Reject act inline: the same-actor rejection
// (loadDecidableApproval, deploy_approvals.go) is enforced server-side,
// so a requester who also happens to hold AbilityDeploy sees the button
// but gets a clear 403 toast rather than the button being hidden (this
// component has no reliable client-side way to know "is the current
// user the same actor who requested this", since a token-authenticated
// dashboard session has no per-request principal identity to compare
// against ahead of time).
export function PendingDeployApprovalBanner({ appName }: { appName: string }) {
  const pending = useDeployApprovalsOptional('pending', appName)
  const approval = pending.data?.[0]
  if (approval) return <DeployApprovalNotice approval={approval} />
  return pending.data ? <LastApprovalOutcome appName={appName} /> : null
}

// Without this a rejected or lapsed request just vanishes. A newer request or deploy replaces it.
function LastApprovalOutcome({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('riskyApprovals')
  const [dismissedId, setDismissedId] = useState('')
  // Newest first, so only the latest request can still need explaining.
  const last = useDeployApprovalsOptional('all', appName).data?.[0]
  const ended = last?.status === 'rejected' || last?.status === 'expired'
  const attempts = useQuery({
    ...deployAttemptsQueryOptions(appName),
    enabled: ended,
  })
  if (!last || !ended || !attempts.data) return null
  const key = `deploy-approval-outcome:${last.id}`
  if (dismissedId === last.id || isBannerDismissed(key)) return null
  const endedAt = Date.parse(last.decided_at ?? last.expires_at)
  if (attempts.data.some((a) => Date.parse(a.started_at) > endedAt)) return null

  return (
    <Alert
      variant="warning"
      role="status"
      className="flex items-start justify-between gap-2 p-3 text-sm"
    >
      <div className="min-w-0">
        <p className="font-medium">
          {last.status === 'rejected'
            ? t('outcome.rejected', {
                requester: last.requested_by_name,
                name: last.approved_by_name ?? t('queue.unknownDecider'),
              })
            : t('outcome.expired', { requester: last.requested_by_name })}
        </p>
        {last.status === 'rejected' && last.reason ? (
          <p className="break-words text-muted-foreground">
            {t('queue.reason', { reason: last.reason })}
          </p>
        ) : null}
      </div>
      <Button
        type="button"
        variant="outline"
        onClick={() => {
          dismissBanner(key)
          setDismissedId(last.id)
        }}
      >
        {t('outcome.dismiss')}
      </Button>
    </Alert>
  )
}

export function DeployApprovalNotice({
  approval,
  showApp = false,
}: Readonly<{ approval: DeployApprovalResource; showApp?: boolean }>) {
  const { t } = useTranslation('deploys')
  const { t: tLifecycle } = useTranslation('lifecycle')
  const appName = approval.service_name
  const approve = useApproveDeployApproval()
  const reject = useRejectDeployApproval()

  const errorTitle = useRef('approvalBanner.approveError')
  const gate = useStepUpGate((err) => {
    toast.add({
      title: t(errorTitle.current),
      description: err instanceof ApiError ? err.message : String(err),
      type: 'error',
    })
  })

  const digest = digestOfImage(approval.image)
  const destructive =
    approval.action === 'delete_app' || approval.action === 'restore_app'
  if (!canDecideApproval(approval.status)) {
    return null
  }

  // The server asks for a fresh step-up per app; the gate asks inline and retries once.
  function handleApprove() {
    const current = approval
    errorTitle.current = 'approvalBanner.approveError'
    void gate.guard(
      { action: 'manage', app: current.service_name },
      async () => {
        const res = await approve.mutateAsync(current)
        if (res.approval.status === 'pending') {
          toast.add({
            title: t('approvalBanner.recorded', {
              received: res.approval.approvals_received ?? 0,
              required: res.approval.approvals_required ?? 0,
            }),
            type: 'success',
          })
          return
        }
        const done = {
          delete_app: () =>
            tLifecycle('removal.approvedDelete', { app: appName }),
          restore_app: () =>
            t('approvalBanner.approvedRestore', { app: appName }),
        }[current.action as string]
        toast.add({
          title: done
            ? done()
            : t('approvalBanner.approved', {
                app: appName,
                image: current.image,
              }),
          type: 'success',
        })
      },
    )
  }

  function handleReject() {
    const current = approval
    errorTitle.current = 'approvalBanner.rejectError'
    void gate.guard(
      { action: 'manage', app: current.service_name },
      async () => {
        await reject.mutateAsync({ id: current.id })
        toast.add({ title: t('approvalBanner.rejected'), type: 'success' })
      },
    )
  }

  return (
    <Alert
      variant="warning"
      role="status"
      className="flex flex-col gap-2 p-3 sm:flex-row sm:items-center sm:justify-between"
    >
      <div className="flex items-start gap-2">
        <CountdownGlassIcon
          className="mt-0.5 size-5 shrink-0"
          aria-hidden="true"
        />
        <div className="text-sm">
          {showApp ? (
            <Link
              to="/apps/$name/overview"
              params={{ name: appName }}
              className="font-medium underline underline-offset-2"
            >
              {appName}
            </Link>
          ) : null}
          <p className="font-medium">
            {destructive ? (
              t(`approvalPrompt.change.${approval.action}`, {
                image: unpinnedImage(approval.image),
              })
            ) : (
              <>
                {t(
                  approval.action === 'promote'
                    ? 'approvalBanner.titlePromote'
                    : 'approvalBanner.titleDeploy',
                )}{' '}
                <span className="break-all font-mono">
                  {unpinnedImage(approval.image)}
                </span>
                {digest ? (
                  <PinnedDigestBadge digest={digest} className="mx-1" />
                ) : null}{' '}
                {t('approvalBanner.awaiting')}
              </>
            )}
          </p>
          {approval.source_service_name ? (
            <p className="text-muted-foreground">
              {t('approvalBanner.from', {
                source: approval.source_service_name,
              })}
            </p>
          ) : null}
          <p className="text-muted-foreground">
            {t(
              destructive
                ? `approvalBanner.requestedByAction.${approval.action}`
                : 'approvalBanner.requestedBy',
              { name: approval.requested_by_name },
            )}
          </p>
          <ApprovalRemoves approval={approval} />
          <HeldStateNote approval={approval} />
          <ApprovalComposeChange approval={approval} />
          {approval.vulnerabilities ? (
            <PromoteVulnNotice vuln={approval.vulnerabilities} />
          ) : null}
          {approval.action === 'deploy' || approval.action === 'promote' ? (
            <Suspense fallback={null}>
              <SbomDiffCard
                appName={approval.source_service_name || appName}
                against={appName}
                image={approval.image}
              />
            </Suspense>
          ) : null}
          {(approval.approvals_required ?? 0) > 1 ? (
            <p className="text-muted-foreground">
              {t(
                destructive
                  ? 'approvalBanner.progressAction'
                  : 'approvalBanner.progress',
                {
                  received: approval.approvals_received ?? 0,
                  required: approval.approvals_required,
                },
              )}
            </p>
          ) : null}
        </div>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={approve.isPending || reject.isPending}
          onClick={handleReject}
        >
          {t('approvalBanner.reject')}
        </Button>
        <Button
          type="button"
          disabled={approve.isPending || reject.isPending}
          onClick={handleApprove}
        >
          {approve.isPending
            ? t('approvalBanner.approving')
            : t('approvalBanner.approve')}
        </Button>
        <Link
          to="/approvals"
          className="inline-flex min-h-10 items-center text-xs underline underline-offset-2"
        >
          {t('approvalBanner.viewQueue')}
        </Link>
      </div>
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
    </Alert>
  )
}
