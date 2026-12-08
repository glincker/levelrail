import * as React from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ActivityGlassIcon,
  MoonGlassIcon,
  RocketGlassIcon,
} from '@thesvg/ui-react'
import type { PaletteItem } from '../commandPaletteData'
import { APP_SETTING_PAGE_PATH, APP_SETTINGS } from '../../lib/appSettingsIndex'

const APP_PATH = /^\/apps\/([^/]+)\//

/** One entry per setting of the app being viewed, opening its panel. */
export function useAppSettingPaletteItems(): PaletteItem[] {
  const navigate = useNavigate()
  const { t, ready } = useTranslation('settingsKit', { useSuspense: false })
  const app = useRouterState({
    select: (s) => APP_PATH.exec(s.location.pathname)?.[1],
  })
  return React.useMemo(() => {
    if (!app || !ready) return []
    const probe: PaletteItem = {
      key: `app-setting-${app}-healthProbe`,
      label: t('palette.open', { setting: t('titles.healthProbe') }),
      group: app,
      icon: <ActivityGlassIcon size="1.4em" />,
      keywords: 'readiness liveness startup probe healthz',
      run: () =>
        void navigate({
          to: '/apps/$name/health',
          params: { name: decodeURIComponent(app) },
          search: { panel: 'healthProbe' },
        }),
    }
    const sleep: PaletteItem = {
      key: `app-setting-${app}-sleep`,
      label: t('palette.open', { setting: t('titles.sleep') }),
      group: app,
      icon: <MoonGlassIcon size="1.4em" />,
      keywords: 'sleep idle scale to zero wake suspend save memory',
      run: () =>
        void navigate({
          to: '/apps/$name/sleep',
          params: { name: decodeURIComponent(app) },
          search: { panel: 'sleep' },
        }),
    }
    const settings: PaletteItem[] = APP_SETTINGS.map((entry) => ({
      key: `app-setting-${app}-${entry.id}`,
      label: t('palette.open', { setting: t(`titles.${entry.id}`) }),
      group: app,
      icon: <RocketGlassIcon size="1.4em" />,
      keywords: entry.keywords,
      run: () =>
        void navigate({
          to: APP_SETTING_PAGE_PATH[entry.page],
          params: { name: decodeURIComponent(app) },
          search: { panel: entry.id },
        }),
    }))
    return [...settings, probe, sleep]
  }, [app, ready, navigate, t])
}

// ref: 214180ca2e39
