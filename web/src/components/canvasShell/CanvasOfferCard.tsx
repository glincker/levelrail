import { useState } from 'react'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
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

// One-time offer for accounts with no chosen mode. Home only and in the page
// flow, so it never pushes other pages down or covers content.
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
    <section
      aria-label={t('shell.offer.title')}
      className="mx-4 mt-2 flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 rounded-xl border border-border bg-card py-1.5 pr-1.5 pl-3 md:mx-(--glinr-page-pad-x)"
    >
      <h2 className="text-sm font-semibold">{t('shell.offer.title')}</h2>
      <p className="hidden min-w-0 flex-1 text-sm text-muted-foreground md:block">
        {t('shell.offer.body')}
      </p>
      <Button
        size="sm"
        className="ml-auto"
        onClick={() => {
          close('canvas')
        }}
      >
        {t('shell.offer.try')}
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={t('shell.offer.dismiss')}
        onClick={() => {
          close('classic')
        }}
      >
        <XGlassIcon aria-hidden="true" size="1.4em" />
      </Button>
    </section>
  )
}

// ref: 2f1e37ddcbe4
