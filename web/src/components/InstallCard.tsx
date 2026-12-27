import { useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { SmartphoneGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { BrowserPushField } from '@/components/BrowserPushField'
import { useIsMobile } from '../hooks/use-mobile'
import {
  canPromptInstall,
  dismissInstallCard,
  installCardDismissed,
  isIOSSafari,
  isStandalone,
  promptInstall,
  subscribeInstallPrompt,
} from '../lib/pwaInstall'

// The push field reports readiness for its own button; the card has nothing to do with it.
const ignoreReady = () => undefined

// Shown on a phone after sign in: step one adds the app to the home screen, step two (once
// installed, or in the installed app) asks for push permission through the existing push field.
export function InstallCard() {
  const { t } = useTranslation('installCard')
  const isMobile = useIsMobile()
  const canPrompt = useSyncExternalStore(
    subscribeInstallPrompt,
    canPromptInstall,
  )
  const dismissed = useSyncExternalStore(
    subscribeInstallPrompt,
    installCardDismissed,
  )
  if (!isMobile || dismissed) return null
  const standalone = isStandalone()
  const ios = isIOSSafari()
  if (!standalone && !canPrompt && !ios) return null

  return (
    <ShellNotice
      kind="installApp"
      tone="accent"
      icon={<SmartphoneGlassIcon />}
      text={standalone ? t('pushTitle') : t('title')}
      dismissLabel={t('dismiss')}
      onDismiss={dismissInstallCard}
      action={
        !standalone && canPrompt ? (
          <Button
            type="button"
            size="sm"
            className="shrink-0"
            onClick={() => {
              void promptInstall()
            }}
          >
            {t('installButton')}
          </Button>
        ) : undefined
      }
      details={
        standalone ? (
          <>
            <p>{t('pushHint')}</p>
            <BrowserPushField onReadyChange={ignoreReady} />
          </>
        ) : (
          <p>{canPrompt ? t('install') : t('iosSteps')}</p>
        )
      }
    />
  )
}
