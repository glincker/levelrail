import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { RelativeTime } from '../kit'
import {
  AGENT_CLIENT_KINDS,
  type AgentIdentity,
  type AgentStatus,
} from '../../queries/agentIdentities'
import { TOKEN_ABILITY_BADGE_VARIANT } from '../../types/token'
import { AgentTimeline } from './AgentTimeline'
import { AgentSessionPlanCard } from './AgentSessionPlanCard'
import { AgentBudgetControl } from './AgentBudgetControl'
import { AgentIdentityActions, type AgentViewer } from './AgentIdentityActions'

const STATUS_VARIANT: Record<AgentStatus, 'success' | 'warning' | 'muted'> = {
  active: 'success',
  suspended: 'warning',
  expired: 'muted',
  revoked: 'muted',
}

function productionKey(agent: AgentIdentity) {
  if (agent.production_approved_by) return 'production.approved'
  if (agent.production_requested) return 'production.pending'
  return 'production.none'
}

export function AgentIdentityRow({
  agent,
  ownerName,
  viewer,
  cli,
  apiURL,
}: Readonly<{
  agent: AgentIdentity
  ownerName: string
  viewer: AgentViewer
  cli: string
  apiURL: string
}>) {
  const { t } = useTranslation('agentIdentities')
  const [showTimeline, setShowTimeline] = useState(false)
  const kind = AGENT_CLIENT_KINDS.find((k) => k === agent.client_kind)
  const waiting =
    agent.status === 'active' &&
    agent.production_requested &&
    !agent.production_approved_by
  const reduced =
    agent.status === 'active' &&
    agent.effective_abilities.length < agent.abilities.length

  return (
    <li className="flex min-w-0 flex-col gap-2 py-3 lg:flex-row lg:items-start lg:justify-between">
      <div className="min-w-0 space-y-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="min-w-0 text-sm font-semibold break-words">
            {agent.name}
          </h3>
          <Badge variant="muted">
            {kind ? t(`client.${kind}`) : agent.client_kind}
          </Badge>
          <Badge variant={STATUS_VARIANT[agent.status]}>
            {t(`status.${agent.status}`)}
          </Badge>
          <Badge variant={agent.production_approved_by ? 'warning' : 'muted'}>
            {t(productionKey(agent))}
          </Badge>
        </div>
        <p className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span className="break-all">
            {t('row.owner', { name: ownerName })}
          </span>
          <span>
            {t('row.expires')} <RelativeTime at={agent.expires_at} />
          </span>
          <span>
            {t('row.lastActive')}{' '}
            {agent.last_active_at ? (
              <RelativeTime at={agent.last_active_at} />
            ) : (
              t('row.never')
            )}
          </span>
          {viewer.isAdmin ? (
            <Link
              to="/settings/audit-log"
              search={{ agent_id: agent.id }}
              className="underline underline-offset-2 hover:text-foreground"
              aria-label={t('row.auditFor', { name: agent.name })}
            >
              {t('row.audit')}
            </Link>
          ) : null}
        </p>
        <div className="flex flex-wrap items-center gap-1">
          {agent.abilities.map((a) => (
            <Badge key={a} variant={TOKEN_ABILITY_BADGE_VARIANT[a]}>
              {a}
            </Badge>
          ))}
          {reduced ? (
            <span className="text-xs text-muted-foreground">
              {t('row.effective', {
                list: agent.effective_abilities.join(', ') || t('row.nothing'),
              })}
            </span>
          ) : null}
        </div>
        {agent.status === 'active' ? (
          <AgentBudgetControl agentId={agent.id} />
        ) : null}
        <Button
          size="sm"
          variant="ghost"
          aria-expanded={showTimeline}
          onClick={() => setShowTimeline((v) => !v)}
        >
          {t('timeline.toggle')}
        </Button>
        {showTimeline ? (
          <>
            <AgentTimeline agentId={agent.id} name={agent.name} />
            <AgentSessionPlanCard agentId={agent.id} cli={cli} />
          </>
        ) : null}
        {waiting ? (
          <p className="text-xs text-muted-foreground">
            {viewer.userId === agent.owner_user_id
              ? t('production.waitingOwn')
              : t('production.waiting')}
          </p>
        ) : null}
      </div>
      <AgentIdentityActions
        agent={agent}
        viewer={viewer}
        cli={cli}
        apiURL={apiURL}
      />
    </li>
  )
}

// ref: ca12e0ada904
