import { useTranslation } from 'react-i18next'
import {
  ArrowLeftGlassIcon,
  ArrowRightGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatAbsolute } from '../../lib/dateFormat'
import type { ServerLink } from '../../queries/serverLinks'
import { StatusShape } from '../kit/StatusShape'
import { PeerApps } from './PeerApps'
import { readableProjects, STATE_SHAPE } from './serverLinksModel'

export type LinkAction = 'compare' | 'access' | 'suspend' | 'resume' | 'revoke'

export function LinkRow({
  link,
  projectName,
  blocked,
  onAction,
}: Readonly<{
  link: ServerLink
  projectName: (id: string) => string
  blocked: boolean
  onAction: (action: LinkAction, link: ServerLink) => void
}>) {
  const { t } = useTranslation('serverLinks')
  const Arrow = link.role === 'dial' ? ArrowRightGlassIcon : ArrowLeftGlassIcon
  const projects = readableProjects(link.grants)
  const pending = link.state === 'pending'
  const gone = link.state === 'revoked'
  const button = (
    action: LinkAction,
    variant: 'outline' | 'ghost' | 'default' = 'outline',
    disabled = false,
  ) => (
    <Button
      size="sm"
      variant={variant}
      disabled={disabled}
      aria-label={t(`actionFor.${action}`, { name: link.name })}
      onClick={() => onAction(action, link)}
    >
      {t(
        pending && action === 'revoke'
          ? 'action.cancelInvite'
          : `action.${action}`,
      )}
    </Button>
  )

  return (
    <li className="flex flex-wrap items-center gap-x-6 gap-y-3 p-(--glinr-card-pad)">
      <div className="flex items-center gap-2 text-muted-foreground">
        <ServerGlassIcon aria-hidden="true" className="size-8" />
        <Arrow aria-hidden="true" className="size-4" />
        <ServerGlassIcon aria-hidden="true" className="size-8" />
      </div>
      <div className="min-w-48 flex-1 space-y-1">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-sm font-semibold">{link.name}</h2>
          <span className="flex items-center gap-1.5 text-xs">
            <StatusShape state={STATE_SHAPE[link.state]} />
            {t(`state.${link.state}`)}
          </span>
        </div>
        <p className="text-xs text-muted-foreground">
          {t(`role.${link.role}`, {
            peer: link.peer_name || link.address || t('unknownPeer'),
          })}
          {link.last_seen_at
            ? ` · ${t('lastSeen', { at: formatAbsolute(new Date(link.last_seen_at)) })}`
            : null}
          {link.state_reason ? ` · ${link.state_reason}` : null}
        </p>
        {pending ? (
          <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
            {(
              [
                ['here', link.local_confirmed_at],
                ['there', link.peer_confirmed_at],
              ] as const
            ).map(([side, at]) => (
              <li key={side} className="flex items-center gap-1.5">
                <StatusShape state={at ? 'healthy' : 'pending'} />
                {t(`confirmed.${side}.${at ? 'yes' : 'no'}`)}
              </li>
            ))}
          </ul>
        ) : null}
        {link.state === 'active' || link.state === 'suspended' ? (
          <ul
            aria-label={t('grants.legend')}
            className="flex flex-wrap gap-1.5"
          >
            {projects.length === 0 ? (
              <li className="text-xs text-muted-foreground">
                {t('grants.nothing')}
              </li>
            ) : (
              projects.map((id) => (
                <li key={id}>
                  <Badge variant="muted">
                    {t('grants.chip', { project: projectName(id) })}
                  </Badge>
                </li>
              ))
            )}
          </ul>
        ) : null}
      </div>
      {gone ? null : (
        <div className="flex flex-wrap items-center gap-2">
          {pending && !link.local_confirmed_at
            ? button('compare', 'default', blocked)
            : null}
          {pending ? null : button('access')}
          {link.state === 'active' ? button('suspend') : null}
          {link.state === 'suspended'
            ? button('resume', 'outline', blocked)
            : null}
          {button('revoke', 'ghost')}
        </div>
      )}
      {link.state === 'active' ? <PeerApps id={link.id} /> : null}
    </li>
  )
}

// ref: 779aafcd2b15
