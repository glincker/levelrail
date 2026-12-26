import { PlatformLine } from './PlatformMark'
import { platformFromParts } from '../lib/clientPlatform'
import { EmptyState } from '@/components/ui/empty-state'
import { useState } from 'react'
import {
  BotGlassIcon,
  ChevronDownGlassIcon,
  KeyGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { RotateCliTokenDialog } from './cli/RotateCliTokenDialog'
import { cliOrigin } from '../lib/cliConnection'
import { RelativeTime } from './kit/RelativeTime'
import { EditTokenNetworksDialog } from './tokens/EditTokenNetworksDialog'
import { RotateTokenDialog } from './tokens/RotateTokenDialog'
import { TokenExpiryCell } from './tokens/TokenExpiryCell'
import { TokenScopeChips } from './tokens/TokenScopeChips'
import { useTokenExpiryPolicy } from '../hooks/useTokenExpiryPolicy'
import { RevokeTokenDialog } from './RevokeTokenDialog'
import {
  ABILITY_LABEL_KEY,
  isPlatformToken,
  TOKEN_ABILITY_BADGE_VARIANT,
} from '../types/token'
import type { TokenResource } from '../types/token'
import { ClipReveal } from '@/components/ui/ClipReveal'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'

// Revoked tokens are never hidden from this list (GET /api/v1/auth/tokens
// keeps returning them per tokens.go's own doc comment on
// handleListTokens), so "revoked" is a row state this table renders
// distinctly, not a filter it applies.

const ACTIVE_NOW_MS = 5 * 60 * 1000

function isActiveNow(lastUsed: string | undefined): boolean {
  return lastUsed ? Date.now() - Date.parse(lastUsed) < ACTIVE_NOW_MS : false
}

interface TokenTableProps {
  tokens: TokenResource[]
  // Ids of CLI tokens the caller owns and may rotate; omitted hides Rotate.
  rotatableIds?: ReadonlySet<string>
}

export function TokenTable({ tokens, rotatableIds }: TokenTableProps) {
  const { t } = useTranslation('settings')
  const real = tokens.filter((tok) => !tok.dev_fixture)
  const fixtures = tokens.filter((tok) => tok.dev_fixture)
  return (
    <div className="space-y-4">
      <TokenRows tokens={real} rotatableIds={rotatableIds} />
      {fixtures.length > 0 ? (
        <Collapsible className="border-t border-border pt-4">
          <CollapsibleTrigger className="group/fixtures flex w-full items-center justify-between gap-2 rounded-(--glinr-radius-sm) text-sm font-medium focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
            <span className="flex items-center gap-2">
              {t('tokens.devFixtureGroup')}
              <Badge variant="muted">
                {t('tokens.devFixtureGroupCount', { count: fixtures.length })}
              </Badge>
            </span>
            <ChevronDownGlassIcon
              className="size-5 text-muted-foreground transition-transform duration-(--glinr-motion-fast) group-data-[panel-open]/fixtures:rotate-180 motion-reduce:transition-none"
              aria-hidden="true"
            />
          </CollapsibleTrigger>
          <CollapsiblePanel className="space-y-3 pt-3">
            <p className="text-sm text-muted-foreground">
              {t('tokens.devFixtureGroupBody')}
            </p>
            <TokenRows tokens={fixtures} />
          </CollapsiblePanel>
        </Collapsible>
      ) : null}
    </div>
  )
}

function TokenRows({ tokens, rotatableIds }: TokenTableProps) {
  const { t } = useTranslation('settings')
  const { t: te } = useTranslation('tokenExpiry')
  const { t: tn } = useTranslation('tokenNetworks')
  const policy = useTokenExpiryPolicy()
  const [now] = useState(() => Date.now())
  const [rotateTarget, setRotateTarget] = useState<TokenResource | null>(null)
  const [editTarget, setEditTarget] = useState<TokenResource | null>(null)
  const [newRotateTarget, setNewRotateTarget] = useState<TokenResource | null>(
    null,
  )
  if (tokens.length === 0) {
    return (
      <EmptyState
        kind="first-run"
        icon={<KeyGlassIcon className="size-5" aria-hidden="true" />}
        title={t('tokens.emptyTitle')}
        description={t('tokens.emptyBody')}
      />
    )
  }

  const columns: ResponsiveColumn<TokenResource>[] = [
    {
      id: 'name',
      primary: true,
      header: t('tokens.name'),
      cell: (token) => (
        <div className="space-y-1">
          <span className="block max-w-64 min-w-32 truncate font-medium text-foreground">
            <ClipReveal text={token.name} />
            {token.name}
          </span>
          {token.client_os ? (
            <PlatformLine
              platform={platformFromParts(
                token.client_os,
                token.client_arch,
                token.client_version,
              )}
              className="text-xs text-muted-foreground"
            />
          ) : null}
          {token.dev_fixture ? (
            <div className="flex flex-wrap items-center gap-1.5">
              <Badge variant="muted">{t('tokens.devFixtureBadge')}</Badge>
              {token.abilities.includes('root') ? (
                <span className="inline-flex items-center gap-1 text-xs text-tone-danger">
                  <TriangleAlertGlassIcon
                    className="size-6 text-tone-warning"
                    aria-hidden="true"
                  />
                  {t('tokens.devFixtureRootWarning')}
                </span>
              ) : null}
            </div>
          ) : null}
        </div>
      ),
    },
    {
      id: 'agent',
      header: t('tokens.agent'),
      priority: 3,
      cell: (token) =>
        token.agent ? (
          <span
            className="inline-flex items-center gap-1.5 text-foreground"
            title={token.agent.description}
          >
            <BotGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            {token.agent.name}
          </span>
        ) : (
          <span className="text-muted-foreground">{t('tokens.none')}</span>
        ),
    },
    {
      id: 'abilities',
      header: t('tokens.abilities'),
      priority: 2,
      cell: (token) => (
        <div className="flex flex-wrap gap-1">
          <TokenScopeChips scope={token.scope} />
          {token.access ? (
            <Badge
              variant={token.access === 'can_change' ? 'destructive' : 'muted'}
            >
              {t(`tokens.access.${token.access}`)}
            </Badge>
          ) : null}
          {token.abilities.map((ability) => (
            <Badge key={ability} variant={TOKEN_ABILITY_BADGE_VARIANT[ability]}>
              {te(`ability.${ABILITY_LABEL_KEY[ability]}`, {
                defaultValue: ability,
              })}
            </Badge>
          ))}
          {(token.allowed_networks ?? []).length > 0 ? (
            <Badge
              variant="info"
              title={tn('badge.title', {
                list: (token.allowed_networks ?? []).join(', '),
              })}
            >
              {tn('badge.label', {
                count: (token.allowed_networks ?? []).length,
              })}
            </Badge>
          ) : null}
        </div>
      ),
    },
    {
      id: 'created',
      header: t('tokens.created'),
      priority: 3,
      cell: (token) => (
        <span className="text-muted-foreground">
          <RelativeTime at={token.created_at} />
        </span>
      ),
    },
    {
      id: 'lastUsed',
      header: t('tokens.lastUsed'),
      priority: 2,
      cell: (token) => (
        <span className="text-muted-foreground">
          {token.last_used_at ? (
            <span className="inline-flex items-center gap-1.5">
              {isActiveNow(token.last_used_at) ? (
                <span
                  className="size-1.5 rounded-full bg-tone-success-solid"
                  role="img"
                  aria-label={t('tokens.activeNow')}
                />
              ) : null}
              <RelativeTime at={token.last_used_at} live />
            </span>
          ) : (
            t('tokens.never')
          )}
        </span>
      ),
    },
    {
      id: 'lastIp',
      header: t('tokens.lastIp'),
      priority: 3,
      cell: (token) => (
        <span className="font-mono text-xs text-muted-foreground">
          {token.last_ip ?? '-'}
        </span>
      ),
    },
    {
      id: 'server',
      header: t('tokens.server'),
      priority: 3,
      cell: (token) => (
        <span className="font-mono text-xs text-muted-foreground">
          {token.instance_id ? token.instance_id.slice(0, 12) : '-'}
        </span>
      ),
    },
    {
      id: 'expires',
      header: t('tokens.expires'),
      cell: (token) => (
        <TokenExpiryCell token={token} now={now} soonDays={policy.soonDays} />
      ),
    },
    {
      id: 'status',
      header: t('tokens.status'),
      cell: (token) =>
        token.revoked_at ? (
          <Badge variant="destructive">
            {t('tokens.revoked')} <RelativeTime at={token.revoked_at} />
          </Badge>
        ) : (
          <Badge variant="success">
            {isActiveNow(token.last_used_at)
              ? t('tokens.activeNow')
              : t('tokens.active')}
          </Badge>
        ),
    },
  ]

  return (
    <>
      <ResponsiveTable
        rows={tokens}
        columns={columns}
        getRowId={(token) => token.id}
        ariaLabel={t('tokens.tableLabel')}
        getRowProps={(token) => ({
          className: token.revoked_at ? 'opacity-60' : undefined,
        })}
        renderActions={(token) =>
          token.revoked_at ? null : (
            <div className="flex flex-wrap justify-end gap-2">
              <Button
                variant="outline"
                size="sm"
                aria-label={tn('edit.aria', { name: token.name })}
                onClick={() => {
                  setEditTarget(token)
                }}
              >
                {tn('edit.button')}
              </Button>
              {rotatableIds?.has(token.id) && cliOrigin(token.name) ? (
                <Button
                  variant="outline"
                  size="sm"
                  aria-label={t('tokens.rotateLabel', { name: token.name })}
                  onClick={() => {
                    setRotateTarget(token)
                  }}
                >
                  {t('tokens.rotate')}
                </Button>
              ) : null}
              {rotatableIds ? null : isPlatformToken(token) ? (
                <Tooltip>
                  <TooltipTrigger
                    render={
                      <span
                        className="inline-flex cursor-not-allowed"
                        tabIndex={0}
                      />
                    }
                  >
                    <Button
                      variant="outline"
                      size="sm"
                      disabled
                      aria-label={t('tokens.rotateLabel', { name: token.name })}
                    >
                      {t('tokens.rotate')}
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>
                    {te('rotate.platformTooltip')}
                  </TooltipContent>
                </Tooltip>
              ) : (
                <Button
                  variant="outline"
                  size="sm"
                  aria-label={t('tokens.rotateLabel', { name: token.name })}
                  onClick={() => {
                    setNewRotateTarget(token)
                  }}
                >
                  {t('tokens.rotate')}
                </Button>
              )}
              <RevokeTokenDialog token={token} />
            </div>
          )
        }
      />
      {editTarget ? (
        <EditTokenNetworksDialog
          token={editTarget}
          open
          onOpenChange={(open) => {
            if (!open) setEditTarget(null)
          }}
        />
      ) : null}
      {newRotateTarget ? (
        <RotateTokenDialog
          token={newRotateTarget}
          grace={policy.grace}
          onClose={() => {
            setNewRotateTarget(null)
          }}
        />
      ) : null}
      {rotateTarget ? (
        <RotateCliTokenDialog
          token={rotateTarget}
          onClose={() => {
            setRotateTarget(null)
          }}
        />
      ) : null}
    </>
  )
}
