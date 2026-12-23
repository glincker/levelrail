import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import {
  CloudGlassIcon,
  KeyGlassIcon,
  PlugGlassIcon,
  UnlinkGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '../components/BrandIcon'
import type { PaletteItem } from '../components/commandPaletteData'
import type { HubAction } from '../components/providerHub/hubActionRules'
import { providerDisplayName } from '../lib/nodeProviders/displayName'
import { nodeProviderBrand } from '../lib/providerBrands'
import { useNodeProviders } from '../queries/nodeProvision'
import { useProviderCatalog } from '../queries/providerCatalog'
import { useAbilities } from './useAbilities'

const HUB_PATH = /^\/hubs\/provider\/([^/]+)\/?$/

function actionIcon(a: HubAction): React.ReactNode {
  if (a === 'disconnect') return <UnlinkGlassIcon size="1.4em" />
  if (a === 'uninstall') return <PlugGlassIcon size="1.4em" />
  return <KeyGlassIcon size="1.4em" />
}

// One "Open hub" entry per connected provider, plus the hub actions on a hub page.
export function usePaletteHubItems(searching = true): PaletteItem[] {
  const { t } = useTranslation('extensions', { keyPrefix: 'hubActions' })
  const navigate = useNavigate()
  const { role, can } = useAbilities()
  const nodes = useNodeProviders(searching).data
  const catalog = useProviderCatalog(searching).data
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const canWrite = role === null || can('write')

  return React.useMemo<PaletteItem[]>(() => {
    const out: PaletteItem[] = []
    const entryOf = (id: string) => catalog?.find((e) => e.id === id)
    const iconFor = (id: string) => {
      const brand = nodeProviderBrand(id) || entryOf(id)?.logo || ''
      return isBrandIconName(brand) ? (
        <BrandIcon name={brand} className="size-[1.4em]" />
      ) : (
        <CloudGlassIcon size="1.4em" />
      )
    }
    const nameOf = (id: string) =>
      providerDisplayName({ id, name: entryOf(id)?.name })
    for (const n of nodes ?? []) {
      if (!n.connected && !n.has_token) continue
      out.push({
        key: `hub-${n.provider}`,
        label: t('palette.open', { name: nameOf(n.provider) }),
        keywords: `hub ${n.provider} ${t('palette.keywords')}`,
        group: 'Settings',
        icon: iconFor(n.provider),
        preview: { kind: 'page', path: `/hubs/provider/${n.provider}` },
        run: () =>
          void navigate({
            to: '/hubs/provider/$providerId',
            params: { providerId: n.provider },
          } as never),
      })
    }
    const here = HUB_PATH.exec(pathname)?.[1]
    if (here && canWrite) {
      const id = decodeURIComponent(here)
      const plugin = entryOf(id)?.source === 'plugin'
      const actions: HubAction[] = plugin
        ? ['rotate', 'update', 'disconnect', 'uninstall']
        : ['rotate', 'disconnect']
      for (const a of actions) {
        out.push({
          key: `hub-action-${a}`,
          label: t(`palette.${a}`, { name: nameOf(id) }),
          keywords: `${a} ${id} ${t('palette.keywords')}`,
          group: 'Actions',
          icon: actionIcon(a),
          preview: { kind: 'page', path: pathname },
          run: () =>
            void navigate({
              to: '/hubs/provider/$providerId',
              params: { providerId: id },
              search: { action: a },
            } as never),
        })
      }
    }
    return out
  }, [t, navigate, nodes, catalog, pathname, canWrite])
}

// ref: 6d0f0c2e5b1a

// ref: 25f0007fe7f5
