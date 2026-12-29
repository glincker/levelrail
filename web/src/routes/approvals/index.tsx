import { BulkDecide } from '../../components/approvals/BulkDecide'
import { ApprovalRemoves } from '../../components/apps/ApprovalRemoves'
import { PromoteVulnNotice } from '../../components/PromoteVulnNotice'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useEnvironmentScope } from '../../lib/environmentScope'
import { useRef, useState } from 'react'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { StepUpDialog } from '../../components/env/StepUpDialog'
import { isStepUpRequired } from '../../queries/envProtection'
import { digestOfImage, unpinnedImage } from '../../lib/imageDigest'
import { PinnedDigestBadge } from '../../components/PinnedDigestBadge'
import { ApprovalComposeChange } from '../../components/deploy/ApprovalComposeChange'
import { ApprovalPrompt } from '../../components/deploy/ApprovalPrompt'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { ApprovalDecisionNote } from '../../components/deploy/ApprovalDecisionNote'
import { RejectApprovalDialog } from '../../components/deploy/RejectApprovalDialog'
import { GavelGlassIcon } from '@thesvg/ui-react'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { EmptyState } from '@/components/ui/empty-state'
import { DeployApprovalStatusBadge } from '@/components/deploy/DeployApprovalStatusBadge'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { heldTarget, isAgentHeld } from '../../lib/agentOperator'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { toast } from '@/components/ui/toast'
import { PageHeader } from '@/components/shell/PageHeader'
import {
  deployApprovalListQueryOptions,
  useApproveDeployApproval,
  useDeployApprovals,
  useRejectDeployApproval,
} from '../../queries/deployApprovals'
import type { DeployApprovalResource } from '../../types/deployApproval'
import { ApiError } from '../../lib/apiError'
import { canDecideApproval } from '../../lib/deployApprovalStatus'
import { formatDateTime } from '@/lib/formatDate'
import { RelativeTime } from '@/components/kit/RelativeTime'
import { downloadCsv } from '@/lib/csvExport'

// Cross-app operational queue for the two-person approval gate on a
// deploy/promote into a protected environment (internal/api/
// deploy_approvals.go): the same "top-level, not under Settings"
// placement routes/backups/index.tsx's own doc comment establishes for
// this category of view (what needs attention right now, not
// configuration). PendingDeployApprovalBanner.tsx surfaces the same data
// scoped to one app's own detail page; this is the place to see every
// pending request across every app at once, and to act on decided
// history via the status filter.
const STATUS_FILTER_VALUES = [
  'pending',
  'all',
  'approving',
  'approved',
  'rejected',
  'expired',
] as const

type StatusValue = (typeof STATUS_FILTER_VALUES)[number]

export const Route = createFileRoute('/approvals/')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { status?: StatusValue } => {
    const status = STATUS_FILTER_VALUES.find((v) => v === search.status)
    return status && status !== 'pending' ? { status } : {}
  },
  loaderDeps: ({ search }) => ({ status: search.status ?? 'pending' }),
  loader: ({ context: { queryClient }, deps }) =>
    queryClient.ensureQueryData(deployApprovalListQueryOptions(deps.status)),
  component: DeployApprovalsPage,
  pendingComponent: DeployApprovalsPending,
})

function formatDate(iso: string): string {
  return formatDateTime(new Date(iso))
}

function RequestedBy({
  approval,
}: Readonly<{ approval: DeployApprovalResource }>) {
  const { t } = useTranslation('agentIdentities')
  if (!isAgentHeld(approval)) {
    // A parked delete names what else it removes, so the approver sees it.
    return (
      <span className="flex flex-col gap-0.5">
        {approval.requested_by_name}
        <ApprovalRemoves approval={approval} />
      </span>
    )
  }
  const { path, provider, connection } = heldTarget(approval)
  return (
    <span className="flex flex-col gap-0.5">
      <span className="flex items-center gap-1.5">
        {approval.requested_by_name}
        <Badge variant="warning">{t('held.label')}</Badge>
      </span>
      <span className="text-xs text-muted-foreground">
        {t('held.context', {
          agent: approval.requested_by_name,
          reason: approval.reason,
        })}
      </span>
      <span className="font-mono text-xs text-muted-foreground">
        {approval.held_method} {path}
      </span>
      {provider ? (
        <span className="text-xs text-muted-foreground">
          {connection === undefined
            ? t('held.forge', { provider })
            : t('held.forgeAccount', {
                provider,
                connection: connection ?? t('held.defaultAccount'),
              })}
        </span>
      ) : null}
    </span>
  )
}

function approvalColumns(
  t: TFunction<'riskyApprovals'>,
): ResponsiveColumn<DeployApprovalResource>[] {
  return [
    {
      id: 'service',
      header: t('queue.columns.service'),
      primary: true,
      cell: (a) => (
        <span>
          <Link
            to="/apps/$name/overview"
            params={{ name: a.service_name }}
            className="text-foreground underline-offset-2 hover:underline"
          >
            {a.service_name}
          </Link>
          {a.source_service_name ? (
            <span className="ml-1 text-xs text-muted-foreground">
              {t('queue.from', { source: a.source_service_name })}
            </span>
          ) : null}
          <ApprovalComposeChange approval={a} />
          {a.vulnerabilities ? (
            <PromoteVulnNotice vuln={a.vulnerabilities} />
          ) : null}
        </span>
      ),
    },
    {
      id: 'action',
      header: t('queue.columns.action'),
      priority: 2,
      cell: (a) => <span>{t(`queue.action.${a.action}`)}</span>,
    },
    {
      id: 'image',
      header: t('queue.columns.image'),
      priority: 2,
      cell: (a) => (
        <span className="font-mono text-xs break-all">
          {unpinnedImage(a.image)}
          {digestOfImage(a.image) ? (
            <PinnedDigestBadge
              digest={digestOfImage(a.image)}
              className="ml-1.5"
            />
          ) : null}
        </span>
      ),
    },
    {
      id: 'status',
      header: t('queue.columns.status'),
      cell: (a) => (
        <span className="flex flex-col items-start gap-0.5">
          <DeployApprovalStatusBadge status={a.status} />
          <ApprovalDecisionNote approval={a} />
          {a.status === 'pending' ? (
            <span className="text-xs text-muted-foreground">
              <RelativeTime at={a.expires_at} live />
            </span>
          ) : null}
          {a.status === 'pending' && (a.approvals_required ?? 0) > 1 ? (
            <span className="text-xs text-muted-foreground">
              {t('queue.progress', {
                received: a.approvals_received ?? 0,
                required: a.approvals_required,
              })}
            </span>
          ) : null}
        </span>
      ),
    },
    {
      id: 'requestedBy',
      header: t('queue.columns.requestedBy'),
      priority: 3,
      cell: (a) => <RequestedBy approval={a} />,
    },
    {
      id: 'created',
      header: t('queue.columns.created'),
      priority: 3,
      cell: (a) => (
        <span className="text-sm text-muted-foreground">
          {formatDate(a.created_at)}
        </span>
      ),
    },
  ]
}

function DeployApprovalsPage() {
  const { t: tQueue } = useTranslation('riskyApprovals')
  const [rejecting, setRejecting] = useState<DeployApprovalResource | null>(
    null,
  )
  const { t } = useTranslation('common')
  const { t: tDeploys } = useTranslation('deploys')
  const { t: tLifecycle } = useTranslation('lifecycle')
  useEnvironmentScope()
  const statusOptions = STATUS_FILTER_VALUES.map((value) => ({
    value,
    label: t(`deployApprovalStatus.${value}`),
  }))
  const status = Route.useSearch().status ?? 'pending'
  const navigate = Route.useNavigate()
  function setStatus(value: string) {
    setSelected(new Set())
    const next = STATUS_FILTER_VALUES.find((v) => v === value)
    void navigate({
      search: next && next !== 'pending' ? { status: next } : {},
      replace: true,
    })
  }
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  const { data: approvals } = useDeployApprovals(status)
  const approve = useApproveDeployApproval()
  const reject = useRejectDeployApproval()
  const [actingID, setActingID] = useState<string | null>(null)

  const errorTitle = useRef('queue.approveError')
  const gate = useStepUpGate((err) => {
    toast.add({
      title: tQueue(errorTitle.current),
      description: err instanceof ApiError ? err.message : String(err),
      type: 'error',
    })
  })
  // A step-up refusal is answered by the dialog, not shown as a page error.
  const decideError = [approve.error, reject.error].find(
    (err) => err && !isStepUpRequired(err),
  )

  // The server may demand a fresh step-up; the gate asks inline and retries once.
  function handleApprove(a: DeployApprovalResource) {
    const { id, image, service_name: serviceName } = a
    errorTitle.current = 'queue.approveError'
    void gate.guard({ action: 'manage', app: serviceName }, async () => {
      setActingID(id)
      try {
        const { approval } = await approve.mutateAsync(a)
        let title = tQueue('queue.approved', { app: serviceName, image })
        if (approval.status === 'pending') {
          title = tDeploys('approvalBanner.recorded', {
            received: approval.approvals_received ?? 0,
            required: approval.approvals_required ?? 0,
          })
        } else if (approval.action === 'delete_app') {
          title = tLifecycle('removal.approvedDelete', { app: serviceName })
        }
        toast.add({ title, type: 'success' })
      } finally {
        setActingID(null)
      }
    })
  }

  function handleReject(id: string, serviceName: string, reason?: string) {
    errorTitle.current = 'queue.rejectError'
    void gate.guard({ action: 'manage', app: serviceName }, async () => {
      setActingID(id)
      try {
        await reject.mutateAsync({ id, reason })
        setRejecting(null)
        toast.add({ title: tQueue('queue.rejected'), type: 'success' })
      } catch (error) {
        // Close first so the step-up dialog does not stack on this one.
        if (isStepUpRequired(error)) setRejecting(null)
        throw error
      } finally {
        setActingID(null)
      }
    })
  }

  function exportCsv() {
    const header = (
      [
        'service',
        'action',
        'image',
        'status',
        'requestedBy',
        'created',
      ] as const
    ).map((c) => tQueue(`queue.columns.${c}`))
    downloadCsv(`approvals-${status}.csv`, [
      header,
      ...approvals.map((a) => [
        a.service_name,
        tQueue(`queue.action.${a.action}`),
        a.image,
        t(`deployApprovalStatus.${a.status}`),
        a.requested_by_name,
        formatDate(a.created_at),
      ]),
    ])
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex items-start gap-3">
          <div className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground">
            <GavelGlassIcon className="size-5" aria-hidden="true" />
          </div>
          <PageHeader
            title={tQueue('queue.title')}
            description={tQueue('queue.description')}
          />
        </div>
        {approvals.length > 0 ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="ml-auto"
            onClick={exportCsv}
          >
            {tQueue('queue.exportCsv')}
          </Button>
        ) : null}
        <Select value={status} onValueChange={(v) => setStatus(v ?? 'pending')}>
          <SelectTrigger
            className="w-40"
            aria-label={tQueue('queue.columns.status')}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {statusOptions.map((opt) => (
              <SelectItem key={opt.value} value={opt.value}>
                {opt.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <ApprovalPrompt />

      <BulkDecide
        rows={approvals.filter(
          (a) => selected.has(a.id) && canDecideApproval(a.status),
        )}
        onClear={() => {
          setSelected(new Set())
        }}
      />

      {approvals.length === 0 ? (
        status === 'pending' ? (
          <EmptyState
            icon={<GavelGlassIcon className="size-6" />}
            title={tQueue('queue.emptyPendingTitle')}
            description={tQueue('queue.emptyPendingBody')}
          />
        ) : (
          <EmptyState
            icon={<GavelGlassIcon className="size-6" />}
            title={tQueue('queue.emptyFilteredTitle')}
            description={tQueue('queue.emptyFilteredBody')}
            action={
              <Button
                size="sm"
                variant="outline"
                onClick={() => setStatus('pending')}
              >
                {tQueue('queue.clearFilter')}
              </Button>
            }
          />
        )
      ) : (
        <ResponsiveTable
          rows={approvals}
          columns={approvalColumns(tQueue)}
          getRowId={(a) => a.id}
          ariaLabel={t('tableLabels.approvals')}
          leading={{
            cell: (a) =>
              canDecideApproval(a.status) ? (
                <input
                  type="checkbox"
                  className="size-4 accent-primary"
                  aria-label={tQueue('bulk.select', { app: a.service_name })}
                  checked={selected.has(a.id)}
                  onChange={(e) => {
                    const next = new Set(selected)
                    if (e.target.checked) next.add(a.id)
                    else next.delete(a.id)
                    setSelected(next)
                  }}
                />
              ) : null,
            width: 'w-8',
          }}
          renderActions={(a) =>
            canDecideApproval(a.status) ? (
              <div className="flex justify-end gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={actingID === a.id}
                  onClick={() => setRejecting(a)}
                >
                  {tQueue('queue.reject')}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  disabled={actingID === a.id}
                  onClick={() => handleApprove(a)}
                >
                  {tQueue('queue.approve')}
                </Button>
              </div>
            ) : null
          }
        />
      )}

      {rejecting ? (
        <RejectApprovalDialog
          appName={rejecting.service_name}
          busy={reject.isPending}
          onClose={() => setRejecting(null)}
          onConfirm={(reason) =>
            handleReject(rejecting.id, rejecting.service_name, reason)
          }
        />
      ) : null}

      {decideError ? (
        <Alert variant="destructive">
          <AlertDescription>{decideError.message}</AlertDescription>
        </Alert>
      ) : null}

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

function DeployApprovalsPending() {
  const { t } = useTranslation('riskyApprovals')
  return (
    <div className="space-y-6">
      <PageHeader title={t('queue.title')} />
      <TableSkeleton columnCount={7} rowCount={5} />
    </div>
  )
}
