import { useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon, ShareGlassIcon } from '@thesvg/ui-react'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import {
  canPromptInstall,
  isIOSSafari,
  isStandalone,
  promptInstall,
  resolveInstallState,
  subscribeInstallPrompt,
} from '../../lib/pwaInstall'

// Explicit install entry for the account menu; hidden once installed or when the browser cannot.
export function InstallAppRow() {
  const { t } = useTranslation('installCard')
  const canPrompt = useSyncExternalStore(
    subscribeInstallPrompt,
    canPromptInstall,
  )
  const state = resolveInstallState({
    standalone: isStandalone(),
    canPrompt,
    ios: isIOSSafari(),
  })
  if (state === 'installable') {
    return (
      <DropdownMenuItem
        onClick={() => {
          void promptInstall()
        }}
      >
        <DownloadGlassIcon size="1.4em" />
        {t('menuInstall')}
      </DropdownMenuItem>
    )
  }
  if (state === 'ios') {
    return (
      <p className="flex items-start gap-2 px-2 py-1.5 text-xs text-muted-foreground">
        <ShareGlassIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
        <span>{t('iosSteps')}</span>
      </p>
    )
  }
  return null
}

// ref: be7922eae0a1
