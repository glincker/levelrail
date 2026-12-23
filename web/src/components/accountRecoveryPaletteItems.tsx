import { useMemo } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import type { PaletteItem } from './commandPaletteData'

/** Cmd+K entry that lands on the Account recovery card. */
export function useAccountRecoveryPaletteItems(): PaletteItem[] {
  const { t } = useTranslation('accountRecovery')
  const navigate = useNavigate()
  const label = t('palette.label')
  const keywords = t('keywords')
  return useMemo(
    () => [
      {
        key: 'action-account-recovery',
        label,
        group: 'Actions',
        icon: <KeyGlassIcon size="1.4em" />,
        keywords,
        run: () => {
          void navigate({ to: '/settings/security', hash: 'account-recovery' })
        },
      },
    ],
    [label, keywords, navigate],
  )
}

// ref: 2cb278d35ff6
