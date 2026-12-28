import { memo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BotGlassIcon,
  EllipsisGlassIcon,
  RefreshCwGlassIcon,
  ShieldGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { StatusBadge } from '@/components/ui/status-badge'
import { cn } from '@/lib/utils'
import { RelativeTime } from '../kit/RelativeTime'
import { RevokeTokenDialog } from '../RevokeTokenDialog'
import { ViewAccessAction } from '../access/ViewAccessAction'
import { EditTokenNetworksDialog } from './EditTokenNetworksDialog'
import { useSetTokenConfirm } from '../../queries/tokens'
import {
  ABILITY_LABEL_KEY,
  isPlatformToken,
  TOKEN_ABILITY_BADGE_VARIANT,
} from '../../types/token'
import { TokenExpiryCell } from './TokenExpiryCell'
import type { ServedToken } from '../../types/tokenList'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { PlatformMark } from '../PlatformMark'
import { usePlatformText } from '../usePlatformText'
import { platformFromParts } from '../../lib/clientPlatform'

// Same grid for the header and every row so columns line up from md up; below it rows stack.
export const ROW_GRID =
  'md:grid md:grid-cols-[1.25rem_minmax(0,2fr)_minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,2.2fr)] md:items-center md:gap-3'

const STATE = {
  active: 'healthy',
  expired: 'expired',
  revoked: 'stopped',
} as const

export function TokenListHeader() {
  const { t } = useTranslation('tokenList')
  return (
    <div
      aria-hidden="true"
      className={cn(
        'hidden border-b border-border px-3 py-2 text-xs font-medium text-muted-foreground',
        ROW_GRID,
        'md:grid',
      )}
    >
      <span />
      <span>{t('columns.name')}</span>
      <span>{t('columns.abilities')}</span>
      <span>{t('columns.created')}</span>
      <span>{t('columns.lastUsed')}</span>
      <span>{t('columns.expires')}</span>
      <span>{t('columns.status')}</span>
    </div>
  )
}

interface TokenRowItemProps {
  token: ServedToken
  selected: boolean
  onSelect: (id: string, shift: boolean) => void
  onRotate: (token: ServedToken) => void
  now: number
  soonDays: number
}

// Memoized: with hundreds of rows loaded, a selection change must not re-render them all.
export const TokenRowItem = memo(function TokenRowItem({
  token,
  selected,
  onSelect,
  onRotate,
  now,
  soonDays,
}: TokenRowItemProps) {
  const { t } = useTranslation('tokenList')
  const { t: te } = useTranslation('tokenExpiry')
  const { t: ts } = useTranslation('settings')
  const { t: tn } = useTranslation('tokenNetworks')
  const [editing, setEditing] = useState(false)
  const setConfirm = useSetTokenConfirm()
  const revoked = token.status === 'revoked'
  const platform = isPlatformToken(token)
  const networks = token.allowed_networks ?? []
  const platformText = usePlatformText()
  const machine = platformFromParts(
    token.client_os,
    token.client_arch,
    token.client_version,
  )
  return (
    <li
      data-list-row
      data-status={token.status}
      className={cn(
        'flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-border/60 px-3 py-2.5 text-sm',
        ROW_GRID,
        selected && 'bg-primary/5',
        revoked && 'opacity-60',
      )}
    >
      <input
        type="checkbox"
        checked={selected}
        aria-label={t('selectRow', { name: token.name })}
        onClick={(e) => {
          onSelect(token.id, e.shiftKey)
        }}
        onChange={() => undefined}
        className="size-4 shrink-0 accent-(--glinr-accent-solid)"
      />
      <div className="flex min-w-0 flex-1 items-center gap-1.5 md:flex-none">
        {token.agent ? (
          <BotGlassIcon
            className="size-4 shrink-0 text-muted-foreground"
            aria-hidden="true"
          />
        ) : null}
        {token.client_os ? (
          <span title={platformText(machine)} className="inline-flex">
            <PlatformMark os={machine.os} className="size-4" />
            <span className="sr-only">{platformText(machine)}</span>
          </span>
        ) : null}
        <span className="truncate font-medium">
          <ClipReveal text={token.name} />
          {token.name}
        </span>
      </div>
      <div className="order-last flex min-w-0 basis-full flex-wrap gap-1 md:order-none md:basis-auto">
        {token.abilities.map((ability) => (
          <Badge key={ability} variant={TOKEN_ABILITY_BADGE_VARIANT[ability]}>
            {te(`ability.${ABILITY_LABEL_KEY[ability]}`, {
              defaultValue: ability,
            })}
          </Badge>
        ))}
        {token.confirm_destructive ? (
          <Badge variant="info" title={t('confirmDestructive.hint')}>
            {t('confirmDestructive.badge')}
          </Badge>
        ) : null}
        {networks.length > 0 ? (
          <Badge
            variant="info"
            title={tn('badge.title', { list: networks.join(', ') })}
          >
            {tn('badge.label', { count: networks.length })}
          </Badge>
        ) : null}
      </div>
      <span className="text-muted-foreground">
        <RelativeTime at={token.created_at} />
      </span>
      <span
        className="text-muted-foreground"
        title={token.last_ip ? t('lastIp', { ip: token.last_ip }) : undefined}
      >
        {token.last_used_at ? (
          <RelativeTime at={token.last_used_at} />
        ) : (
          t('never')
        )}
      </span>
      <div className="text-muted-foreground">
        {token.status === 'active' && (token.expires_at || token.revokes_at) ? (
          <TokenExpiryCell token={token} now={now} soonDays={soonDays} />
        ) : token.expires_at ? (
          <RelativeTime at={token.expires_at} />
        ) : (
          t('noExpiry')
        )}
      </div>
      <div className="ml-auto flex flex-wrap items-center gap-2 md:ml-0">
        <StatusBadge
          state={STATE[token.status]}
          label={t(`status.${token.status}`)}
        />
        {revoked ? null : (
          <>
            <span data-row-primary className="contents">
              <ViewAccessAction kind="token" id={token.id} name={token.name} />
            </span>
            <Button
              variant="outline"
              size="sm"
              aria-label={tn('edit.aria', { name: token.name })}
              onClick={() => {
                setEditing(true)
              }}
            >
              {tn('edit.button')}
            </Button>
            <RevokeTokenDialog
              token={token}
              renderTrigger={(openRevoke) => (
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={ts('tokens.rowActions', {
                          name: token.name,
                        })}
                      />
                    }
                  >
                    <EllipsisGlassIcon size="1.4em" />
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem
                      disabled={platform}
                      onClick={() => {
                        onRotate(token)
                      }}
                    >
                      <RefreshCwGlassIcon size="1.4em" />
                      {ts('tokens.rotate')}
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      disabled={platform || setConfirm.isPending}
                      title={t('confirmDestructive.hint')}
                      onClick={() => {
                        setConfirm.mutate({
                          id: token.id,
                          required: !token.confirm_destructive,
                        })
                      }}
                    >
                      <ShieldGlassIcon size="1.4em" />
                      {token.confirm_destructive
                        ? t('confirmDestructive.off')
                        : t('confirmDestructive.require')}
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      className="text-destructive"
                      onClick={openRevoke}
                    >
                      <TrashGlassIcon size="1.4em" />
                      {ts('tokens.revoke')}
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              )}
            />
            {editing ? (
              <EditTokenNetworksDialog
                token={token}
                open
                onOpenChange={setEditing}
              />
            ) : null}
          </>
        )}
      </div>
    </li>
  )
})
