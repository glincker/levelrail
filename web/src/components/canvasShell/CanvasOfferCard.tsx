import { useState } from 'react'
import { LayoutGridGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { useShellMode } from '../../hooks/useViewMode'
import { SHELL_OFFER_KEY, type ShellMode } from '../../lib/viewMode'
import { useSuppressBubble } from '../../lib/getStartedBubble'
import { shouldShowOffer } from '../../queries/viewMode'
import { FirstAppSteps } from '../onboarding/FirstAppSteps'

function offerSeen(): boolean {
  try {
    return window.localStorage.getItem(SHELL_OFFER_KEY) === '1'
  } catch {
    return true
  }
}

function markOfferSeen() {
  try {
    window.localStorage.setItem(SHELL_OFFER_KEY, '1')
  } catch {
    // Storage can be blocked; the card then shows once per load.
  }
}

// One-time offer for accounts with no chosen mode. Home only.
export function CanvasOfferCard({ onHome }: Readonly<{ onHome?: boolean }>) {
  const t = useUntypedNamespaceT('canvas')
  const { mode, setMode, available, accountLoaded, accountShell } =
    useShellMode()
  const [hidden, setHidden] = useState(offerSeen)
  const canDeploy = useCanDeploy()
  const eligible = shouldShowOffer({
    available,
    mode,
    accountLoaded,
    accountShell,
    locallyHidden: hidden,
  })
  const showOffer = eligible && onHome === true
  useSuppressBubble(showOffer)
  if (!showOffer) {
    // Read-only users cannot create apps, so the guide stays hidden.
    return mode === 'canvas' && canDeploy ? <FirstAppSteps /> : null
  }
  const close = (choice: ShellMode) => {
    markOfferSeen()
    setHidden(true)
    setMode(choice)
  }
  return (
    <ShellNotice
      kind="canvasOffer"
      tone="accent"
      icon={<LayoutGridGlassIcon />}
      text={t('shell.offer.title')}
      dismissLabel={t('shell.offer.dismiss')}
      onDismiss={() => {
        close('classic')
      }}
      action={
        <Button
          size="sm"
          className="shrink-0"
          onClick={() => {
            close('canvas')
          }}
        >
          {t('shell.offer.try')}
        </Button>
      }
      details={<p>{t('shell.offer.body')}</p>}
    />
  )
}

// ref: 2f1e37ddcbe4
