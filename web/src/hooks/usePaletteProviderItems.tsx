import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import {
  CloudGlassIcon,
  PlugGlassIcon,
  PlusGlassIcon,
  CoinsGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '../components/BrandIcon'
import type { PaletteItem } from '../components/commandPaletteData'
import {
  BETA_FEATURES_PATH,
  isFeatureLocked,
  lockedSearch,
} from '../lib/experimental'
import { NODE_PROVIDER_REGISTRY } from '../lib/nodeProviders/registry'
import { nodeProviderBrand } from '../lib/providerBrands'
import { useProviderCatalog } from '../queries/providerCatalog'
import { useAbilities } from './useAbilities'
import { useExperimentalFeatures } from './useExperimental'

const PROVIDERS_PATH = '/settings/node-providers'
const PLUGINS_PATH = '/settings/plugins'

function providerIcon(brand: string): React.ReactNode {
  return isBrandIconName(brand) ? (
    <BrandIcon name={brand} className="size-[1.4em]" />
  ) : (
    <CloudGlassIcon size="1.4em" />
  )
}

// Cloud provider and plugin entries. Providers come from the built in registry
// and the server catalog, so an installed plugin is searchable with no code change.
export function usePaletteProviderItems(searching = true): PaletteItem[] {
  const { t } = useTranslation('palette')
  const navigate = useNavigate()
  const { role, can } = useAbilities()
  const experimental = useExperimentalFeatures()
  const catalog = useProviderCatalog(searching).data
  // Unknown role stays allowed: the server enforces, only a known viewer loses the entries.
  const canWrite = role === null || can('write')
  const canRoot = role === null || can('root')

  return React.useMemo<PaletteItem[]>(() => {
    const go = (to: string, search?: Record<string, string>) => () =>
      void navigate({ to, search } as never)
    const words = t('cloud.keywords')
    const out: PaletteItem[] = []
    if (canWrite) {
      out.push(
        {
          key: 'action-add-server',
          label: t('cloud.addServer'),
          keywords: t('cloud.addServerKeywords'),
          group: 'Actions',
          icon: <PlusGlassIcon size="1.4em" />,
          preview: { kind: 'page', path: '/nodes' },
          run: () => void navigate({ to: '/nodes', search: { add: 1 } }),
        },
        {
          key: 'action-connect-cloud',
          label: t('cloud.connect'),
          keywords: words,
          group: 'Actions',
          icon: <CloudGlassIcon size="1.4em" />,
          preview: { kind: 'page', path: PROVIDERS_PATH },
          run: go(PROVIDERS_PATH),
        },
        {
          key: 'action-spend-budget',
          label: t('cloud.budget'),
          keywords: t('cloud.budgetKeywords'),
          group: 'Actions',
          icon: <CoinsGlassIcon size="1.4em" />,
          preview: { kind: 'page', path: '/costs' },
          run: go('/costs'),
        },
      )
    }
    // Plugin install needs root; a switched off flag still lists it, leading to Beta features.
    if (canRoot) {
      const locked = isFeatureLocked('plugins', experimental)
      out.push({
        key: 'action-install-plugin',
        label: t('cloud.installPlugin'),
        keywords: t('cloud.pluginKeywords'),
        group: 'Actions',
        icon: <PlugGlassIcon size="1.4em" />,
        preview: { kind: 'page', path: PLUGINS_PATH },
        ...(locked ? { subtitle: t('cloud.pluginLocked'), locked: true } : {}),
        run: locked
          ? go(BETA_FEATURES_PATH, { ...lockedSearch('plugins') })
          : go(PLUGINS_PATH),
      })
    }

    const seen = new Set<string>()
    const provider = (
      id: string,
      name: string,
      brand: string,
      state: string,
      search?: Record<string, string>,
    ) => {
      if (seen.has(id)) return
      seen.add(id)
      out.push({
        key: `provider-${id}`,
        label: name,
        subtitle: state,
        keywords: `${t('cloud.providerKeywords')} ${id}`,
        group: 'Settings',
        icon: providerIcon(brand),
        preview: { kind: 'page', path: PROVIDERS_PATH },
        run: go(PROVIDERS_PATH, search),
      })
    }
    for (const e of NODE_PROVIDER_REGISTRY) {
      provider(e.id, e.label, e.brand, t('cloud.builtin'), { connect: e.id })
    }
    for (const c of catalog ?? []) {
      if (c.source === 'builtin') continue
      const installed = c.installed || c.source === 'plugin'
      if (!installed && !canRoot) continue
      provider(
        c.id,
        c.name,
        nodeProviderBrand(c.id) || c.logo,
        installed ? t('cloud.installed') : t('cloud.installable'),
        installed ? { connect: c.id } : undefined,
      )
    }
    return out
  }, [t, navigate, canWrite, canRoot, experimental, catalog])
}

// ref: 76552eaba4b0
