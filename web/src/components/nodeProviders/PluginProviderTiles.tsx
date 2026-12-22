import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CloudGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { InstallSheet } from '@/components/extensions/InstallSheet'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { isProviderConnected } from '@/lib/providerConnectionState'
import { nodeProviderBrand } from '@/lib/providerBrands'
import { NODE_PROVIDER_REGISTRY } from '@/lib/nodeProviders/registry'
import type { ProviderCatalogEntry } from '@/lib/nodeProviders/catalog'
import { useNodeProviders } from '@/queries/nodeProvision'
import {
  useProviderCatalog,
  useRefreshProviders,
} from '@/queries/providerCatalog'
import { UrlDialog } from '../kit/UrlDialog'
import { useUrlDialog } from '../kit/useUrlDialog'
import { PluginCredentialForm } from './PluginCredentialForm'
import { ProviderModalHeader } from './ProviderModalHeader'

const BUILTIN_IDS = new Set<string>(NODE_PROVIDER_REGISTRY.map((e) => e.id))

function Mark({ logo, muted }: { logo: string; muted: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={`grid size-10 shrink-0 place-items-center rounded-full bg-card shadow-(--glinr-elev-1) ring-1 ring-foreground/10 ${muted ? 'opacity-70' : ''}`}
    >
      {isBrandIconName(logo) ? (
        <BrandIcon name={logo} className="size-5" />
      ) : (
        <CloudGlassIcon className="size-5" />
      )}
    </span>
  )
}

function Tile({
  entry,
  connected,
  onInstall,
}: {
  entry: ProviderCatalogEntry
  connected: boolean
  onInstall: (e: ProviderCatalogEntry) => void
}) {
  const { t } = useTranslation('extensions')
  const triggerRef = useRef<HTMLButtonElement>(null)
  const dialog = useUrlDialog(entry.id, 'connect')
  const installed = entry.installed || entry.source === 'plugin'
  const mismatch = !entry.contractOk
  const hint = mismatch
    ? t('tile.needsNewer')
    : installed
      ? connected
        ? t('providers.connected')
        : t('providers.notConnected')
      : entry.publisher || t('facts.unknown')
  return (
    <li className="min-w-0">
      <div className="flex items-center gap-3 rounded-(--glinr-radius-card) bg-card p-3 shadow-(--glinr-elev-1)">
        <Mark
          logo={nodeProviderBrand(entry.id) || entry.logo}
          muted={!installed}
        />
        <div className="min-w-0 flex-1">
          <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm font-medium">
            <span className="min-w-0 break-words">{entry.name}</span>
            <Badge variant="outline">{t('providers.badge')}</Badge>
            {entry.trustTier ? (
              <Badge
                variant={entry.trustTier === 'verified' ? 'success' : 'muted'}
              >
                {t(`trust.${entry.trustTier}`, {
                  defaultValue: entry.trustTier,
                })}
              </Badge>
            ) : null}
          </p>
          <p
            className={`truncate text-xs ${connected && installed ? 'text-tone-success' : 'text-muted-foreground'}`}
          >
            {hint}
          </p>
        </div>
        {installed ? (
          <Button
            ref={triggerRef}
            type="button"
            size="sm"
            variant="outline"
            className="max-sm:min-h-8"
            aria-label={t('providers.connectFor', { name: entry.name })}
            onClick={() => dialog.open()}
          >
            {connected ? t('providers.update') : t('providers.connect')}
          </Button>
        ) : (
          <Button
            type="button"
            size="sm"
            className="max-sm:min-h-8"
            disabled={mismatch}
            aria-label={t('providers.installFor', { name: entry.name })}
            onClick={() => onInstall(entry)}
          >
            {t('install')}
          </Button>
        )}
      </div>
      {installed ? (
        <UrlDialog
          value={entry.id}
          returnFocusRef={triggerRef}
          title={t('cred.title', { name: entry.name })}
          description={t('cred.description')}
          aside={<ProviderModalHeader providerId={entry.id} entry={entry} />}
        >
          <PluginCredentialForm
            provider={entry.id}
            entry={entry}
            fields={entry.credentialFields}
            onSaved={dialog.close}
            onCancel={dialog.close}
            showHeader={false}
          />
        </UrlDialog>
      ) : null}
    </li>
  )
}

// Plugin providers beside the built in cards: installed ones connect, installable ones open the install sheet.
export function PluginProviderTiles() {
  const { t } = useTranslation('extensions')
  const catalog = useProviderCatalog()
  const providers = useNodeProviders().data
  const refresh = useRefreshProviders()
  const [installing, setInstalling] = useState<ProviderCatalogEntry | null>(
    null,
  )
  const entries = (catalog.data ?? []).filter(
    (e) => e.source !== 'builtin' && !BUILTIN_IDS.has(e.id),
  )
  if (entries.length === 0) return null
  const connectedIds = new Set(
    (providers ?? []).filter(isProviderConnected).map((p) => p.provider),
  )
  return (
    <section aria-labelledby="plugin-providers-heading" className="space-y-3">
      <h2 id="plugin-providers-heading" className="text-sm font-medium">
        {t('providers.title')}
      </h2>
      <ul
        aria-label={t('providers.listLabel')}
        className="grid gap-3 @lg:grid-cols-2 @4xl:grid-cols-3"
      >
        {entries.map((e) => (
          <Tile
            key={e.id}
            entry={e}
            connected={connectedIds.has(e.id)}
            onInstall={setInstalling}
          />
        ))}
      </ul>
      {installing ? (
        <InstallSheet
          key={installing.id}
          entry={installing}
          onReady={() => void refresh()}
          onClose={() => setInstalling(null)}
        />
      ) : null}
    </section>
  )
}

// ref: 9a1280e6e97d
