import { createElement, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BotGlassIcon } from '@thesvg/ui-react'
import { Link } from '@tanstack/react-router'
import { Badge } from './ui/badge'
import { ResponsiveTable, type ResponsiveColumn } from './ui/responsive-table'
import { CLIENT_KIND_LABELS, type AuditLogEntry } from '../queries/auditLog'
import { auditFriendlyLabel } from '../lib/auditLabels'
import { auditActionIcon, auditActorIcon } from '../lib/auditIcons'
import { formatDateTime } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { AuditEntryDetails } from './audit/AuditEntryDetails'

// domainApp resolves a domain tag to its owning app, for a link to that
// app's own domains page (domains/certificates.tsx and
// CertificateCenterTable.tsx already treat a domain owned by no current
// app as an orphaned row to display plainly rather than link, the same
// fallback DomainTag below applies).
export type DomainAppLookup = Map<string, string>

function DomainTag({
  domain,
  domainApp,
}: {
  domain: string
  domainApp?: DomainAppLookup
}) {
  const appName = domainApp?.get(domain)
  if (!appName) {
    return (
      <span className="font-mono text-xs text-muted-foreground">{domain}</span>
    )
  }
  return (
    <Link
      to="/apps/$name/domains"
      params={{ name: appName }}
      className="font-mono text-xs text-foreground underline-offset-2 hover:underline"
    >
      {domain}
    </Link>
  )
}

export const AUDIT_VIRTUALIZE_OVER = 50
// Distance from the end of the list at which the next page is requested.
const END_REACHED_PX = 200

function formatDate(iso: string): string {
  return formatDateTime(new Date(iso))
}

function StatusBadge({ status }: { status: number }) {
  const ok = status >= 200 && status < 300
  return <Badge variant={ok ? 'success' : 'destructive'}>{status}</Badge>
}

function ClientKindBadge({ clientKind }: { clientKind: string }) {
  return (
    <Badge variant="outline">
      {CLIENT_KIND_LABELS[clientKind] ?? clientKind}
    </Badge>
  )
}

function ActorCell({
  entry,
  onPick,
}: {
  entry: AuditLogEntry
  onPick?: (actor: string) => void
}) {
  const { t } = useTranslation('auditLog')
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-1.5 font-medium text-foreground">
      {createElement(auditActorIcon(entry), {
        className: 'size-4.5 shrink-0 text-muted-foreground',
        'aria-hidden': true,
      })}
      {onPick ? (
        <button
          type="button"
          className="min-w-0 rounded-sm text-left break-all underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          aria-label={t('filters.onlyActor', { actor: entry.actor_name })}
          onClick={() => {
            onPick(entry.actor_name)
          }}
        >
          {entry.actor_name}
        </button>
      ) : (
        <span className="min-w-0 break-all">{entry.actor_name}</span>
      )}
      <Badge variant="outline">{entry.actor_type}</Badge>
    </span>
  )
}

function AgentCell({ entry }: { entry: AuditLogEntry }) {
  const { t } = useTranslation('auditLog')
  if (!entry.agent_name) {
    return <span className="text-muted-foreground">{t('table.noAgent')}</span>
  }
  return (
    <span
      className="inline-flex items-center gap-1.5 text-foreground"
      title={entry.agent_client}
    >
      <BotGlassIcon
        className="size-5 text-muted-foreground"
        aria-hidden="true"
      />
      {entry.agent_name}
    </span>
  )
}

// AbilityCell shows a specific, human-readable label and domain tag for
// an entry auditFriendlyLabel recognizes (certificate issuance, renewal,
// upload, removal); every other entry keeps the raw ability string it
// always showed, so an ability with no mapping yet is never hidden.
function AbilityCell({
  entry,
  domainApp,
}: {
  entry: AuditLogEntry
  domainApp?: DomainAppLookup
}) {
  const { t } = useTranslation('auditLog')
  const friendly = auditFriendlyLabel(entry)
  if (!friendly) {
    return (
      <span className="flex min-w-0 items-center gap-1.5">
        {createElement(auditActionIcon(entry.method), {
          className: 'size-4.5 shrink-0 text-muted-foreground',
          'aria-hidden': true,
        })}
        <span className="min-w-0 break-all">{entry.ability}</span>
      </span>
    )
  }
  const FriendlyIcon = friendly.icon
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      <FriendlyIcon
        className="size-4.5 shrink-0 text-muted-foreground"
        aria-hidden="true"
      />
      <span>{t(friendly.labelKey)}</span>
      {friendly.domain ? (
        <DomainTag domain={friendly.domain} domainApp={domainApp} />
      ) : null}
    </span>
  )
}

export function AuditLogTable({
  entries,
  domainApp,
  onEndReached,
  onActorPick,
}: {
  entries: AuditLogEntry[]
  domainApp?: DomainAppLookup
  onEndReached?: () => void
  onActorPick?: (actor: string) => void
}) {
  const { t } = useTranslation('auditLog')
  const [selected, setSelected] = useState<AuditLogEntry | null>(null)
  const columns = useMemo<ResponsiveColumn<AuditLogEntry>[]>(
    () => [
      {
        id: 'actor',
        primary: true,
        header: t('table.actor'),
        cell: (e) => <ActorCell entry={e} onPick={onActorPick} />,
      },
      {
        id: 'ability',
        header: t('table.ability'),
        cell: (e) => <AbilityCell entry={e} domainApp={domainApp} />,
      },
      {
        id: 'status',
        header: t('table.status'),
        width: 'w-20',
        cell: (e) => <StatusBadge status={e.status_code} />,
      },
      {
        id: 'time',
        header: t('table.time'),
        priority: 2,
        width: 'w-44',
        cell: (e) => (
          <span className="text-muted-foreground">
            {formatDate(e.created_at)}
          </span>
        ),
      },
      {
        id: 'client',
        header: t('table.client'),
        priority: 2,
        width: 'w-24',
        cell: (e) => <ClientKindBadge clientKind={e.client_kind} />,
      },
      {
        id: 'method',
        header: t('table.method'),
        priority: 3,
        width: 'w-20',
        cell: (e) => <span className="font-mono text-xs">{e.method}</span>,
      },
      {
        id: 'path',
        header: t('table.path'),
        priority: 3,
        cell: (e) => (
          <span className="block truncate font-mono text-xs">
            <ClipReveal text={e.path} />
            {e.path}
          </span>
        ),
      },
      {
        id: 'agent',
        header: t('table.agent'),
        priority: 3,
        width: 'w-32',
        cell: (e) => <AgentCell entry={e} />,
      },
    ],
    [t, domainApp, onActorPick],
  )
  return (
    // Scroll does not bubble, so catch the table's own scroll area on capture.
    <div
      onScrollCapture={(e) => {
        const el = e.target as HTMLElement
        if (el.scrollHeight - el.scrollTop - el.clientHeight < END_REACHED_PX) {
          onEndReached?.()
        }
      }}
    >
      <ResponsiveTable
        rows={entries}
        columns={columns}
        getRowId={(e) => e.id}
        onRowClick={setSelected}
        ariaLabel={t('table.label')}
        virtualizeOver={AUDIT_VIRTUALIZE_OVER}
        scrollHeightClass="h-[60vh]"
      />
      {selected ? (
        <AuditEntryDetails entry={selected} onClose={() => setSelected(null)} />
      ) : null}
    </div>
  )
}
