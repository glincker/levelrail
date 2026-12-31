import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { BotGlassIcon } from '@thesvg/ui-react'
import { LoadError } from '../LoadError'
import { AgentReportCard } from './AgentReportCard'
import { Badge } from '../ui/badge'
import { Button } from '../ui/button'
import { EmptyState } from '../ui/empty-state'
import { TableSkeleton } from '../ui/table-skeleton'
import {
  fetchAgentActivity,
  type AgentActivityEntry,
  type AuditLogQueryOptions,
} from '../../queries/auditLog'
import { fetchDeployApprovals } from '../../queries/deployApprovals'
import { auditFriendlyLabel } from '../../lib/auditLabels'
import type { DeployApprovalResource } from '../../types/deployApproval'
import { formatDateTime } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'

const AGENT_ACTIVITY_LIMIT = 200
function ApprovalCell({ approval }: { approval?: DeployApprovalResource }) {
  const { t } = useTranslation('auditLog')
  if (!approval) {
    return (
      <span className="text-muted-foreground">
        {t('agentActivity.noApproval')}
      </span>
    )
  }
  return (
    <Link
      to="/approvals"
      className="text-foreground underline-offset-2 hover:underline"
    >
      {approval.approved_by_name
        ? t('agentActivity.approvedBy', { name: approval.approved_by_name })
        : t(`agentActivity.status.${approval.status}`)}
    </Link>
  )
}

function ActivityRow({
  entry,
  approvals,
}: {
  entry: AgentActivityEntry
  approvals: Map<string, DeployApprovalResource>
}) {
  const { t } = useTranslation('auditLog')
  const friendly = auditFriendlyLabel(entry)
  const id = entry.approval_id
  const summary = friendly
    ? t(friendly.labelKey)
    : t('agentActivity.summary', { method: entry.method, path: entry.path })
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 text-sm">
      <BotGlassIcon
        className="size-5 text-muted-foreground"
        aria-hidden="true"
      />
      <span className="font-medium text-foreground">
        {entry.agent_name || entry.actor_name}
      </span>
      <Badge variant="outline">{entry.client_kind}</Badge>
      <span className="min-w-0 flex-1 truncate">
        <ClipReveal text={entry.path} />
        {summary}
      </span>
      <Badge variant={entry.status_code < 400 ? 'success' : 'destructive'}>
        {entry.status_code}
      </Badge>
      <ApprovalCell approval={id ? approvals.get(id) : undefined} />
      <time className="text-muted-foreground" dateTime={entry.created_at}>
        {formatDateTime(new Date(entry.created_at))}
      </time>
    </li>
  )
}

export default function AgentActivityPanel({
  filters = {},
}: {
  // The page's own audit filters, honored by the agent-activity endpoint too.
  filters?: AuditLogQueryOptions
}) {
  const { t } = useTranslation('auditLog')
  const log = useInfiniteQuery({
    queryKey: ['agent-activity', filters],
    queryFn: ({ pageParam }) =>
      fetchAgentActivity({
        ...filters,
        limit: AGENT_ACTIVITY_LIMIT,
        before: pageParam,
      }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) =>
      last.length < AGENT_ACTIVITY_LIMIT ? undefined : last.at(-1)?.created_at,
  })
  const approvalsQuery = useQuery({
    queryKey: ['deploy-approvals', 'agent-activity'],
    queryFn: ({ signal }) => fetchDeployApprovals('all', undefined, '', signal),
    retry: false,
  })
  const rows = log.data?.pages.flat() ?? []
  const approvals = useMemo(
    () => new Map((approvalsQuery.data ?? []).map((a) => [a.id, a])),
    [approvalsQuery.data],
  )
  if (log.isPending) return <TableSkeleton columnCount={6} rowCount={6} />
  if (log.isError && rows.length === 0) {
    return <LoadError error={log.error} onRetry={() => void log.refetch()} />
  }
  if (rows.length === 0) {
    return (
      <EmptyState
        className="gap-2 border-0 bg-transparent py-4"
        icon={<BotGlassIcon className="size-6" />}
        title={t('agentActivity.emptyTitle')}
        description={t('agentActivity.emptyDescription')}
      />
    )
  }
  return (
    <div className="space-y-3">
      <AgentReportCard />
      <ul
        className="divide-y divide-border"
        aria-label={t('agentActivity.label')}
      >
        {rows.map((e) => (
          <ActivityRow key={e.id} entry={e} approvals={approvals} />
        ))}
      </ul>
      {log.isError ? (
        <LoadError error={log.error} onRetry={() => void log.fetchNextPage()} />
      ) : log.hasNextPage ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={log.isFetchingNextPage}
          onClick={() => void log.fetchNextPage()}
        >
          {log.isFetchingNextPage
            ? t('filters.loading')
            : t('filters.loadOlder')}
        </Button>
      ) : null}
    </div>
  )
}
