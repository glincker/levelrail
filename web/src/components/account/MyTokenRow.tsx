import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  EllipsisGlassIcon,
  KeyGlassIcon,
  RotateCcwGlassIcon,
  ShieldCheckGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { ActionMenu } from '@/components/kit'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { GlassTile } from '@/components/ui/glass-tile'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { RelativeTime } from '../kit/RelativeTime'
import { RevokeTokenDialog } from '../RevokeTokenDialog'
import { EditTokenNetworksDialog } from '../tokens/EditTokenNetworksDialog'
import { RotateTokenDialog } from '../tokens/RotateTokenDialog'
import { TokenExpiryCell } from '../tokens/TokenExpiryCell'
import { TokenScopeChips } from '../tokens/TokenScopeChips'
import type { TokenExpiryPolicy } from '../../hooks/useTokenExpiryPolicy'
import {
  ABILITY_LABEL_KEY,
  isPlatformToken,
  type TokenResource,
} from '../../types/token'

/** One of my tokens on one line; the full table with every column lives on the tokens page. */
export function MyTokenRow({
  token,
  now,
  policy,
}: {
  token: TokenResource
  now: number
  policy: TokenExpiryPolicy
}) {
  const { t } = useTranslation('settings')
  const { t: tn } = useTranslation('tokenNetworks')
  const { t: te } = useTranslation('tokenExpiry')
  const [dialog, setDialog] = useState<'networks' | 'rotate' | null>(null)
  const networks = token.allowed_networks ?? []
  const platform = isPlatformToken(token)
  return (
    <li className="flex items-center gap-3 py-3 first:pt-0 last:pb-0">
      <GlassTile>
        <KeyGlassIcon />
      </GlassTile>
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-1.5">
        <div className="min-w-0 flex-1 basis-56 space-y-0.5">
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <TruncatedText
              as="span"
              text={token.name}
              className="max-w-full text-sm font-medium"
            />
            {token.access ? (
              <Badge
                variant={token.access === 'can_change' ? 'warning' : 'muted'}
              >
                {t(`tokens.access.${token.access}`)}
              </Badge>
            ) : null}
            {token.agent ? (
              <Badge variant="muted" title={token.agent.description}>
                {token.agent.name}
              </Badge>
            ) : null}
            <TokenScopeChips scope={token.scope} />
            {networks.length > 0 ? (
              <Badge
                variant="info"
                title={tn('badge.title', { list: networks.join(', ') })}
              >
                {tn('badge.label', { count: networks.length })}
              </Badge>
            ) : null}
          </div>
          <p className="text-xs text-muted-foreground">
            {t('tokens.lastUsed')}{' '}
            {token.last_used_at ? (
              <RelativeTime at={token.last_used_at} live />
            ) : (
              t('tokens.never').toLocaleLowerCase()
            )}
            {token.last_ip ? `, ${token.last_ip}` : ''}
          </p>
          <TruncatedText
            as="p"
            text={token.abilities
              .map((a) =>
                te(`ability.${ABILITY_LABEL_KEY[a]}`, { defaultValue: a }),
              )
              .join(', ')}
            className="text-xs text-muted-foreground"
          />
        </div>
        <div className="shrink-0 text-xs">
          <TokenExpiryCell token={token} now={now} soonDays={policy.soonDays} />
        </div>
      </div>
      <RevokeTokenDialog
        token={token}
        renderTrigger={(openRevoke) => (
          <ActionMenu
            trigger={
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                className="max-md:min-h-11 max-md:min-w-11"
                aria-label={t('tokens.rowActions', { name: token.name })}
              >
                <EllipsisGlassIcon size="1.4em" aria-hidden="true" />
              </Button>
            }
            items={[
              {
                id: 'networks',
                label: tn('edit.button'),
                icon: <ShieldCheckGlassIcon aria-hidden="true" />,
                onSelect: () => setDialog('networks'),
              },
              {
                id: 'rotate',
                label: t('tokens.rotate'),
                icon: <RotateCcwGlassIcon aria-hidden="true" />,
                disabled: platform,
                description: platform
                  ? te('rotate.platformTooltip')
                  : undefined,
                onSelect: () => setDialog('rotate'),
              },
              {
                id: 'revoke',
                label: t('tokens.revoke'),
                icon: <TrashGlassIcon aria-hidden="true" />,
                tone: 'danger',
                onSelect: openRevoke,
              },
            ]}
          />
        )}
      />
      {dialog === 'networks' ? (
        <EditTokenNetworksDialog
          token={token}
          open
          onOpenChange={(open) => {
            if (!open) setDialog(null)
          }}
        />
      ) : null}
      {dialog === 'rotate' ? (
        <RotateTokenDialog
          token={token}
          grace={policy.grace}
          onClose={() => setDialog(null)}
        />
      ) : null}
    </li>
  )
}
