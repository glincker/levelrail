import { isModuleOff } from '../lib/experimental'
import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import {
  FolderGlassIcon,
  GlobeGlassIcon,
  KeyboardGlassIcon,
  SettingsGlassIcon,
  TerminalGlassIcon,
  UsersGlassIcon,
} from '@thesvg/ui-react'
import { usePageActions } from '@/lib/pageActions'
import { openCliModal } from '@/lib/cliModalStore'
import { openOrgSwitcher } from '@/lib/orgSwitcherStore'
import { useQuery } from '@tanstack/react-query'
import { teamListQueryOptions } from '../queries/teams'
import { useTheme, type Theme } from '../components/ThemeProvider'
import {
  mergeSettingsEntries,
  navModelEntries,
  routeEntryItem,
  THEME_ACTION,
  type PaletteItem,
} from '../components/commandPaletteData'
import {
  domainFromPath,
  useTrafficPaletteItems,
} from '../components/trafficPaletteItems'
import { useAccountRecoveryPaletteItems } from '../components/accountRecoveryPaletteItems'
import { useMailPaletteItems } from '../components/mailPaletteItems'
import { useResourcePaletteItems } from '../components/resourcePaletteItems'
import { useAppTabPaletteItems } from '../components/apps/useAppTabPaletteItems'
import { useAppSettingPaletteItems } from '../components/apps/useAppSettingPaletteItems'
import { useStatusSettingPaletteItems } from '../components/statusSettings/useStatusSettingPaletteItems'
import { useItemContextPaletteItems } from '../components/palette/useItemContextPaletteItems'
import { useSettingsPaletteEntries } from '../lib/settingsPaletteEntries'
import { useExperimentalFeatures } from './useExperimental'
import { usePalettePageActions } from './usePalettePageActions'
import { useProblemPaletteItems } from './useProblemPaletteItems'
import { usePaletteProviderItems } from './usePaletteProviderItems'
import { usePaletteHubItems } from './usePaletteHubItems'
import { visibleFields } from '../lib/paletteFields'
import { useAbilities } from './useAbilities'

const NEXT_THEME: Record<Theme, Theme> = {
  light: 'dark',
  dark: 'oled',
  oled: 'system',
  system: 'light',
}
const NO_DOMAINS: readonly never[] = []

// Client-only entries (routes, page actions, theme); entities come from the search service.
export function usePaletteBaseItems(
  onShowShortcuts?: () => void,
  searching = false,
): PaletteItem[] {
  const navigate = useNavigate()
  const { t } = useTranslation('palette')
  const { t: tCommon } = useTranslation()
  const { t: tCli } = useTranslation('signIn', { useSuspense: false })
  const { theme, setTheme } = useTheme()
  const pageActions = usePageActions()
  const experimental = useExperimentalFeatures()
  const currentDomain = useRouterState({
    select: (st) => domainFromPath(st.location.pathname),
  })
  const traffic = useTrafficPaletteItems({
    domains: NO_DOMAINS,
    query: '',
    currentDomain,
  })
  const resourceItems = useResourcePaletteItems()
  const appTabItems = useAppTabPaletteItems()
  const appSettingItems = useAppSettingPaletteItems()
  const statusSettingItems = useStatusSettingPaletteItems()
  const mailItems = useMailPaletteItems()
  const recoveryItems = useAccountRecoveryPaletteItems()
  const pageActionItems = usePalettePageActions()
  const problemItems = useProblemPaletteItems()
  const itemContextItems = useItemContextPaletteItems()
  const settingsEntries = useSettingsPaletteEntries()
  const providerItems = usePaletteProviderItems(searching)
  const hubItems = usePaletteHubItems(searching)
  const { data: orgs } = useQuery(teamListQueryOptions())
  const multiOrg = (orgs?.length ?? 0) > 1
  // `can` is a new function each render, so the memo keys on the answer.
  const isRoot = useAbilities().can('root')

  return React.useMemo<PaletteItem[]>(() => {
    const go =
      (
        to: string,
        params?: Record<string, string>,
        search?: Record<string, string>,
        hash?: string,
      ) =>
      () =>
        void navigate(
          search ? { to, params, search, hash } : { to, params, hash },
        )
    const merged = mergeSettingsEntries(settingsEntries)
    const navEntries = navModelEntries(merged, (id, fallback) =>
      tCommon(`shell.nav.${id}`, { defaultValue: fallback }),
    )
    const entries = [...merged, ...navEntries].filter(
      (e) => !isModuleOff(e.feature, experimental),
    )
    const items: PaletteItem[] = entries.map((e) =>
      routeEntryItem(
        e,
        experimental,
        go,
        tCommon('shell.locked.paletteSubtitle'),
      ),
    )
    // Breadcrumb under each settings row says where it leads.
    for (const i of items) {
      if (i.group !== 'Settings' || i.locked || i.key === 'settings-hub')
        continue
      i.subtitle = i.subtitle
        ? t('crumb.area', { area: i.subtitle })
        : t('crumb.root')
    }
    for (const f of visibleFields(() => isRoot)) {
      const feature = 'feature' in f ? f.feature : undefined
      if (isModuleOff(feature, experimental)) continue
      const item = routeEntryItem(
        {
          key: `field-${f.id}`,
          label: t(`fields.${f.id}.label`),
          keywords: t(`fields.${f.id}.keywords`),
          group: 'page' in f ? 'Navigate' : 'Settings',
          icon: <SettingsGlassIcon size="1.4em" />,
          to: f.to,
          search: 'search' in f ? f.search : undefined,
          hash: 'hash' in f ? f.hash : undefined,
          feature,
        },
        experimental,
        go,
        tCommon('shell.locked.paletteSubtitle'),
      )
      const area = t(`fields.areas.${f.area}`)
      items.push({
        ...item,
        hint: undefined,
        subtitle: item.locked
          ? item.subtitle
          : 'page' in f
            ? area
            : t('crumb.area', { area }),
      })
    }
    const createWords = t('create.keywords')
    for (const i of items) {
      if (i.key.startsWith('action-create-') || i.key === 'action-new-app') {
        i.keywords = `${createWords} ${i.keywords ?? ''}`.trim()
      } else if (i.group === 'Navigate') {
        i.keywords = `${t('goTo')} ${i.keywords ?? ''}`.trim()
      }
    }
    items.push(
      {
        key: 'action-create-domain',
        label: t('create.domain'),
        keywords: createWords,
        group: 'Actions',
        icon: <GlobeGlassIcon size="1.4em" />,
        run: go('/domains'),
      },
      {
        key: 'action-create-project',
        label: t('create.project'),
        keywords: createWords,
        group: 'Actions',
        icon: <FolderGlassIcon size="1.4em" />,
        run: go('/projects'),
      },
    )
    for (const a of pageActions) items.push({ ...a, group: 'Actions' })
    items.push({ ...THEME_ACTION, run: () => setTheme(NEXT_THEME[theme]) })
    if (onShowShortcuts) {
      items.push({
        key: 'action-shortcuts',
        label: t('keyboardShortcuts'),
        keywords: t('keyboardShortcutsKeywords'),
        group: 'Actions',
        icon: <KeyboardGlassIcon size="1.4em" />,
        run: onShowShortcuts,
      })
    }
    if (multiOrg) {
      items.push({
        key: 'action-switch-org',
        label: t('switchOrg'),
        keywords: t('switchOrgKeywords'),
        group: 'Actions',
        icon: <UsersGlassIcon size="1.4em" />,
        run: openOrgSwitcher,
      })
    }
    items.push({
      key: 'action-cli-setup',
      label: tCli('cliModal.openAction'),
      keywords: tCli('cliModal.openKeywords'),
      group: 'Actions',
      icon: <TerminalGlassIcon size="1.4em" />,
      run: openCliModal,
    })
    items.push(
      ...traffic.base,
      ...resourceItems,
      ...appTabItems,
      ...appSettingItems,
      ...statusSettingItems,
      ...mailItems,
      ...recoveryItems,
      ...pageActionItems,
      ...itemContextItems,
      ...problemItems,
      ...providerItems,
      ...hubItems,
    )
    // Two sources may offer one page; the later, more specific item wins in place.
    return [...new Map(items.map((i) => [i.key, i])).values()]
  }, [
    navigate,
    setTheme,
    theme,
    traffic.base,
    resourceItems,
    appTabItems,
    appSettingItems,
    statusSettingItems,
    mailItems,
    recoveryItems,
    pageActionItems,
    itemContextItems,
    problemItems,
    providerItems,
    hubItems,
    multiOrg,
    isRoot,
    onShowShortcuts,
    pageActions,
    settingsEntries,
    experimental,
    t,
    tCommon,
    tCli,
  ])
}
