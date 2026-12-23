import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { formatDateTime } from '@/lib/formatDate'
import { undoLink } from '../../lib/agentOperator'
import { auditFriendlyLabel } from '../../lib/auditLabels'
import { AUDIT_RANGES, isAuditRange, type AuditRange } from '@/queries/auditLog'
import {
  useAgentTimeline,
  type AgentRisk,
  type AgentTimelineEntry,
} from '../../queries/agentTimeline'
import { ClipReveal } from '@/components/ui/ClipReveal'

const RISK_VARIANT: Record<AgentRisk, 'info' | 'warning' | 'destructive'> = {
  deploy: 'info',
  rollback: 'warning',
  delete: 'destructive',
  config: 'warning',
}

function TimelineRow({ entry }: Readonly<{ entry: AgentTimelineEntry }>) {
  const { t } = useTranslation('agentIdentities')
  const { t: tAudit } = useTranslation('auditLog')
  const friendly = auditFriendlyLabel(entry)
  const action = friendly
    ? tAudit(friendly.labelKey)
    : t('timeline.action', { method: entry.method, path: entry.path })
  const link = undoLink(entry.undo)
  const undoLabel = entry.undo ? t(`timeline.undo.${entry.undo.kind}`) : ''
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5 text-xs">
      <time
        className="w-36 shrink-0 text-muted-foreground"
        dateTime={entry.created_at}
      >
        {formatDateTime(new Date(entry.created_at))}
      </time>
      <span className="min-w-0 flex-1 truncate">
        <ClipReveal text={entry.path} />
        {action}
      </span>
      {entry.risk ? (
        <Badge variant={RISK_VARIANT[entry.risk]}>
          {t(`timeline.risk.${entry.risk}`)}
        </Badge>
      ) : null}
      <Badge variant={entry.status_code < 400 ? 'success' : 'destructive'}>
        {entry.status_code}
      </Badge>
      {link ? (
        <Link
          to={link.to}
          params={link.name ? { name: link.name } : undefined}
          className="font-medium underline underline-offset-2 hover:text-foreground"
          aria-label={t('timeline.undoFor', { undo: undoLabel, action })}
        >
          {undoLabel}
        </Link>
      ) : null}
    </li>
  )
}

export function AgentTimeline({
  agentId,
  name,
}: Readonly<{ agentId: string; name: string }>) {
  const { t } = useTranslation('agentIdentities')
  const { t: tAudit } = useTranslation('auditLog')
  const [range, setRange] = useState<AuditRange>('24h')
  const q = useAgentTimeline(agentId, range)
  const rows = q.data?.pages.flat() ?? []
  return (
    <section
      className="space-y-1 rounded-md border border-border p-2"
      aria-label={t('timeline.title', { name })}
    >
      <NativeSelect
        className="h-8 text-xs"
        aria-label={t('timeline.rangeLabel')}
        value={range}
        onChange={(e) => {
          if (isAuditRange(e.target.value)) setRange(e.target.value)
        }}
      >
        {AUDIT_RANGES.map((r) => (
          <option key={r} value={r}>
            {tAudit(`filters.range.${r}`)}
          </option>
        ))}
      </NativeSelect>
      {q.isPending ? (
        <p className="text-xs text-muted-foreground">{t('timeline.loading')}</p>
      ) : null}
      {q.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {t('timeline.failed')}
        </p>
      ) : null}
      {q.isSuccess && rows.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('timeline.empty')}</p>
      ) : null}
      {rows.length > 0 ? (
        <ul className="divide-y divide-border">
          {rows.map((e) => (
            <TimelineRow key={e.id} entry={e} />
          ))}
        </ul>
      ) : null}
      {q.hasNextPage ? (
        <Button
          size="sm"
          variant="outline"
          disabled={q.isFetchingNextPage}
          onClick={() => void q.fetchNextPage()}
        >
          {t('timeline.loadOlder')}
        </Button>
      ) : null}
    </section>
  )
}

// ref: f95c51decbd0
