import { ApprovalRemoves } from '../../components/apps/ApprovalRemoves'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useEnvironmentScope } from '../../lib/environmentScope'
import { useState } from 'react'
import { digestOfImage, unpinnedImage } from '../../lib/imageDigest'
import { PinnedDigestBadge } from '../../components/PinnedDigestBadge'
import { ApprovalComposeChange } from '../../components/deploy/ApprovalComposeChange'
import { ApprovalPrompt } from '../../components/deploy/ApprovalPrompt'
import { useTranslation } from 'react-i18next'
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

// Cross-app operational queue for the two-person approval gate on a
// deploy/promote into a protected environment (internal/api/
// deploy_approvals.go): the same "top-level, not under Settings"
// placement routes/backups/index.tsx's own doc comment establishes for
// this category of view (what needs attention right now, not
// configuration). PendingDeployApprovalBanner.tsx surfaces the same data
// scoped to one app's own detail page; this is the place to see every
// pending request across every app at once, and to act on decided
// history via the status filter.
export const Route = createFileRoute('/approvals/')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(deployApprovalListQueryOptions('pending')),
  component: DeployApprovalsPage,
  pendingComponent: DeployApprovalsPending,
})

const STATUS_FILTER_VALUES = [
  'pending',
  'all',
  'approving',
  'approved',
  'rejected',
  'expired',
] as const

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

const COLUMNS: ResponsiveColumn<DeployApprovalResource>[] = [
  {
    id: 'service',
    header: 'Service',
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
            from {a.source_service_name}
          </span>
        ) : null}
        <ApprovalComposeChange approval={a} />
      </span>
    ),
  },
  {
    id: 'action',
    header: 'Action',
    priority: 2,
    cell: (a) => <span className="capitalize">{a.action}</span>,
  },
  {
    id: 'image',
    header: 'Image',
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
    header: 'Status',
    cell: (a) => <DeployApprovalStatusBadge status={a.status} />,
  },
  {
    id: 'requestedBy',
    header: 'Requested by',
    priority: 3,
    cell: (a) => <RequestedBy approval={a} />,
  },
  {
    id: 'created',
    header: 'Created',
    priority: 3,
    cell: (a) => (
      <span className="text-sm text-muted-foreground">
        {formatDate(a.created_at)}
      </span>
    ),
  },
]

function DeployApprovalsPage() {
  const { t } = useTranslation('common')
  const { t: tDeploys } = useTranslation('deploys')
  const { t: tLifecycle } = useTranslation('lifecycle')
  useEnvironmentScope()
  const statusOptions = STATUS_FILTER_VALUES.map((value) => ({
    value,
    label: t(`deployApprovalStatus.${value}`),
  }))
  const [status, setStatus] = useState('pending')
  const { data: approvals } = useDeployApprovals(status)
  const approve = useApproveDeployApproval()
  const reject = useRejectDeployApproval()
  const [actingID, setActingID] = useState<string | null>(null)

  function handleApprove(id: string, image: string, serviceName: string) {
    setActingID(id)
    approve.mutate(id, {
      onSuccess: ({ approval }) => {
        let title = `Approved: ${serviceName} now targets ${image}.`
        if (approval.status === 'pending') {
          title = tDeploys('approvalBanner.recorded', {
            received: approval.approvals_received ?? 0,
            required: approval.approvals_required ?? 0,
          })
        } else if (approval.action === 'delete_app') {
          title = tLifecycle('removal.approvedDelete', { app: serviceName })
        }
        toast.add({ title, type: 'success' })
      },
      onError: (err) => {
        toast.add({
          title: 'Could not approve.',
          description: err instanceof ApiError ? err.message : String(err),
          type: 'error',
        })
      },
      onSettled: () => setActingID(null),
    })
  }

  function handleReject(id: string) {
    setActingID(id)
    reject.mutate(
      { id },
      {
        onSuccess: () => {
          toast.add({ title: 'Deploy approval rejected.', type: 'success' })
        },
        onError: (err) => {
          toast.add({
            title: 'Could not reject.',
            description: err instanceof ApiError ? err.message : String(err),
            type: 'error',
          })
        },
        onSettled: () => setActingID(null),
      },
    )
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex items-start gap-3">
          <div className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground">
            <GavelGlassIcon className="size-5" aria-hidden="true" />
          </div>
          <PageHeader
            title="Deploy approvals"
            description="The two-person gate a deploy or promote into a protected environment goes through. The same user or token that requested one cannot also approve or reject it."
          />
        </div>
        <Select value={status} onValueChange={(v) => setStatus(v ?? 'pending')}>
          <SelectTrigger className="w-40">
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

      {approvals.length === 0 ? (
        status === 'pending' ? (
          <EmptyState
            icon={<GavelGlassIcon className="size-6" />}
            title="Nothing pending"
            description="No deploy or promote is waiting on approval right now."
          />
        ) : (
          <EmptyState
            icon={<GavelGlassIcon className="size-6" />}
            title="No approvals match this filter"
            description={`No ${status} approvals to show.`}
            action={
              <Button
                size="sm"
                variant="outline"
                onClick={() => setStatus('pending')}
              >
                Clear filter
              </Button>
            }
          />
        )
      ) : (
        <ResponsiveTable
          rows={approvals}
          columns={COLUMNS}
          getRowId={(a) => a.id}
          ariaLabel={t('tableLabels.approvals')}
          renderActions={(a) =>
            canDecideApproval(a.status) ? (
              <div className="flex justify-end gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={actingID === a.id}
                  onClick={() => handleReject(a.id)}
                >
                  Reject
                </Button>
                <Button
                  type="button"
                  size="sm"
                  disabled={actingID === a.id}
                  onClick={() => handleApprove(a.id, a.image, a.service_name)}
                >
                  Approve
                </Button>
              </div>
            ) : (
              <span className="text-xs text-muted-foreground">
                {a.decided_at ? `by ${a.approved_by_name ?? 'unknown'}` : ''}
              </span>
            )
          }
        />
      )}

      {approve.isError || reject.isError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {(approve.error ?? reject.error)?.message}
          </AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}

function DeployApprovalsPending() {
  return (
    <div className="space-y-6">
      <PageHeader title="Deploy approvals" />
      <TableSkeleton columnCount={7} rowCount={5} />
    </div>
  )
}
