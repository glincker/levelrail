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

// One-time card offering Canvas to accounts that have not chosen a mode.
// In the page flow on phones, so it never covers content there.
export function CanvasOfferCard() {
  const t = useUntypedNamespaceT('canvas')
  const { mode, setMode, available, accountLoaded, accountShell } =
    useShellMode()
  const [hidden, setHidden] = useState(offerSeen)
  const canDeploy = useCanDeploy()
  const showOffer = shouldShowOffer({
    available,
    mode,
    accountLoaded,
    accountShell,
    locallyHidden: hidden,
  })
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
      className="mx-4 mt-3 flex shrink-0 flex-col gap-2 rounded-xl border border-border bg-card p-4 shadow-lg md:fixed md:right-4 md:bottom-4 md:z-40 md:m-0 md:w-80"
    >
      <div className="flex items-start justify-between gap-2">
        <h2 className="text-sm font-semibold">{t('shell.offer.title')}</h2>
        <button
          type="button"
          aria-label={t('shell.offer.dismiss')}
          onClick={() => close('classic')}
          className="inline-flex items-center justify-center rounded-md p-1 text-muted-foreground outline-hidden max-md:min-h-11 max-md:min-w-11 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
        >
          <XGlassIcon aria-hidden="true" className="size-4" />
        </button>
      </div>
      <p className="text-sm text-muted-foreground">{t('shell.offer.body')}</p>
      <div className="flex gap-2">
        <Button
          size="sm"
          onClick={() => {
            close('canvas')
          }}
        >
          {t('shell.offer.try')}
        </Button>
        <Button size="sm" variant="ghost" onClick={() => close('classic')}>
          {t('shell.offer.later')}
        </Button>
      </div>
    </section>
  )
}

// ref: 2f1e37ddcbe4
