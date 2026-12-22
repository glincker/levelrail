import { providerDisplayName } from '../../lib/nodeProviders/displayName'
import { useRef } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { SettingsGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { ProviderRowStatus } from '../cloudProvider/ProviderRowStatus'
import { RelativeTime } from '../kit/RelativeTime'
import { useUrlDialog } from '../kit/useUrlDialog'
import { nodeProviderBrand } from '../../lib/providerBrands'
import {
  isProviderConnected,
  providerAccounts,
  providerStatus,
} from '../../lib/providerConnectionState'
import type { NodeProviderResource } from '../../types/nodeProvision'
import { CONNECT_DIALOG_PARAMS } from './connectDialogParams'
import { NodeProviderAccounts } from './NodeProviderAccounts'
import { NodeProviderConnectDialog } from './NodeProviderConnectDialog'
import { ProviderFaultBoundary } from './ProviderFault'
import { providerHintKey, providerNameKey } from './providerKeys'

const RING = {
  connected: 'ring-tone-success-border bg-tone-success-soft',
  failed: 'ring-tone-danger-border bg-tone-danger-soft',
  attention: 'ring-tone-warning-border bg-tone-warning-soft',
  idle: 'ring-border bg-muted/40',
} as const

// Logo disc inside a health ring: the ring colour is the connection state.
function LogoDisc({
  provider,
  state,
}: {
  provider: string
  state: keyof typeof RING
}) {
  const brand = nodeProviderBrand(provider)
  return (
    <span
      aria-hidden="true"
      className={cn(
        'grid size-10 shrink-0 place-items-center rounded-full ring-2',
        RING[state],
      )}
    >
      <span className="grid size-7 place-items-center rounded-full bg-card shadow-(--glinr-elev-1)">
        {isBrandIconName(brand) ? (
          <BrandIcon name={brand} className="size-4" />
        ) : (
          <span className="text-xs font-medium">
            {provider.slice(0, 1).toUpperCase()}
          </span>
        )}
      </span>
    </span>
  )
}

function ProviderCardBody({ provider }: { provider: NodeProviderResource }) {
  const { t } = useTranslation(['settings', 'nodes'])
  const { t: tc } = useTranslation('cloudProvider')
  const triggerRef = useRef<HTMLButtonElement>(null)
  const dialog = useUrlDialog(
    provider.provider,
    'connect',
    CONNECT_DIALOG_PARAMS,
  )
  const nameKey = providerNameKey(provider.provider)
  const hintKey = providerHintKey(provider.provider)
  const label = nameKey ? t(nameKey) : providerDisplayName(provider)
  const connected = isProviderConnected(provider)
  const failed = providerStatus(provider) === 'test_failed'
  const accounts = providerAccounts(provider)
  const attention = accounts.some(
    (a) => a.needs_relogin || a.status !== 'active',
  )
  const relogin = accounts.some((a) => a.needs_relogin)
  const state = failed
    ? 'failed'
    : attention
      ? 'attention'
      : connected
        ? 'connected'
        : 'idle'
  const account =
    provider.label && provider.provider === 'custom'
      ? [provider.label, provider.location].filter(Boolean).join(', ')
      : ''

  return (
    <li className="min-w-0">
      <Card size="sm" interactive className="relative h-full gap-2">
        <div className="flex items-center gap-3 px-(--card-spacing)">
          <LogoDisc provider={provider.provider} state={state} />
          <div className="min-w-0 flex-1">
            <p className="truncate text-sm font-medium">
              <Link
                to="/integrations/cloud/$provider"
                params={{ provider: provider.provider }}
                className="rounded-sm after:absolute after:inset-0 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2"
              >
                {label}
              </Link>
            </p>
            <p
              className={cn(
                'text-xs',
                failed
                  ? 'text-tone-danger'
                  : attention
                    ? 'text-tone-warning'
                    : connected
                      ? 'text-tone-success'
                      : 'text-muted-foreground',
              )}
            >
              {failed
                ? t('nodeProviders.testFailed')
                : attention
                  ? relogin
                    ? tc('linkedAccounts.relogin')
                    : tc('linkedAccounts.attention')
                  : connected
                    ? t('nodeProviders.connected')
                    : t('nodeProviders.notConnected')}
            </p>
          </div>
          <Button
            ref={triggerRef}
            type="button"
            variant="outline"
            size="sm"
            className="relative z-10"
            aria-label={t('nodeProviders.configureFor', { provider: label })}
            onClick={() => {
              dialog.open()
            }}
          >
            {connected ? (
              <SettingsGlassIcon size="1.4em" aria-hidden="true" />
            ) : null}
            {provider.has_token
              ? t('nodeProviders.update')
              : t('nodeProviders.connect')}
          </Button>
        </div>
        <div className="px-(--card-spacing) text-xs text-muted-foreground">
          <p className="truncate">{account || (hintKey ? t(hintKey) : '')}</p>
          {failed && provider.last_test_detail ? (
            <p className="truncate text-tone-danger">
              {provider.last_test_detail}
            </p>
          ) : null}
          {connected && provider.connected_by ? (
            <p className="truncate">
              {t('nodeProviders.connectedBy', { name: provider.connected_by })}
              {provider.last_tested_at ? (
                <>
                  {' · '}
                  {t('nodeProviders.lastTested')}{' '}
                  <RelativeTime at={provider.last_tested_at} />
                </>
              ) : null}
            </p>
          ) : null}
          {connected && provider.provider !== 'custom' ? (
            <ProviderRowStatus provider={provider.provider} />
          ) : null}
        </div>
        {connected || accounts.length > 0 ? (
          <div className="px-(--card-spacing)">
            <NodeProviderAccounts provider={provider} />
          </div>
        ) : null}
      </Card>
      <NodeProviderConnectDialog
        provider={provider}
        label={label}
        dialog={dialog}
        returnFocusRef={triggerRef}
      />
    </li>
  )
}

// A render fault in one provider shows a small notice and leaves the rest of the list alone.
export function ProviderCard({ provider }: { provider: NodeProviderResource }) {
  return (
    <ProviderFaultBoundary provider={provider.provider} asListItem>
      <ProviderCardBody provider={provider} />
    </ProviderFaultBoundary>
  )
}

// ref: cfba2eb59f31
