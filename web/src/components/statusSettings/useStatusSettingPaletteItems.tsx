import * as React from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RadioTowerGlassIcon } from '@thesvg/ui-react'
import type { PaletteItem } from '../commandPaletteData'
import { STATUS_SETTINGS } from '../../lib/statusPageSettingsIndex'

const PATH = '/settings/status-page'

/** One entry per setting while on the status page, opening its panel. */
export function useStatusSettingPaletteItems(): PaletteItem[] {
  const navigate = useNavigate()
  const { t, ready } = useTranslation('settingsKit', { useSuspense: false })
  const here = useRouterState({
    select: (s) => s.location.pathname === PATH,
  })
  return React.useMemo(() => {
    if (!here || !ready) return []
    return STATUS_SETTINGS.map((entry) => ({
      key: `status-setting-${entry.key}`,
      label: t('palette.open', { setting: t(`sp.${entry.key}.title`) }),
      group: t('spPage'),
      icon: <RadioTowerGlassIcon size="1.4em" />,
      keywords: entry.keywords,
      run: () => void navigate({ to: PATH, search: { panel: entry.id } }),
    }))
  }, [here, ready, navigate, t])
}

// ref: 7bb5550ce38b
