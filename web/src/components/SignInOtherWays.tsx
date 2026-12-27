import { KeyGlassIcon, TerminalGlassIcon } from '@thesvg/ui-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { isDesktopShell, requestDesktopSignIn } from '../lib/sessionLinkHash'
import { DESKTOP_ANSWER_WAIT_MS } from '../lib/signInTimings'
import { LockedOutDialog } from './LockedOutDialog'
import { Button } from './ui/button'

const METHOD =
  'inline-flex min-h-11 flex-1 max-[23rem]:flex-auto max-[23rem]:px-2 max-[23rem]:gap-1 items-center justify-center gap-2 rounded-lg border border-border/70 px-2 text-sm text-muted-foreground hover:bg-muted/50 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring'

/** SignInOtherWays is one quiet row; commands live on their own screen. */
export function SignInOtherWays({
  onUseCode,
  onUseTerminal,
  username,
}: {
  onUseCode?: () => void
  onUseTerminal: () => void
  // What this browser typed or remembered, never anything from the URL.
  username?: string
}) {
  const { t } = useTranslation('signIn')
  const [desktop, setDesktop] = useState<'idle' | 'waiting' | 'silent'>('idle')
  useEffect(() => {
    if (desktop !== 'waiting') {
      return
    }
    const id = window.setTimeout(() => {
      setDesktop('silent')
    }, DESKTOP_ANSWER_WAIT_MS)
    return () => {
      window.clearTimeout(id)
    }
  }, [desktop])
  return (
    <div className="space-y-2">
      {isDesktopShell() ? (
        <>
          <Button
            type="button"
            variant="outline"
            className="w-full"
            disabled={desktop === 'waiting'}
            onClick={() => {
              setDesktop('waiting')
              requestDesktopSignIn()
            }}
          >
            {t('otherWays.desktop')}
          </Button>
          <p
            role="status"
            className="text-center text-xs text-muted-foreground"
          >
            {desktop === 'waiting' ? t('otherWays.desktopWaiting') : null}
            {desktop === 'silent' ? t('otherWays.desktopSilent') : null}
          </p>
        </>
      ) : null}
      <div
        role="group"
        aria-label={t('otherWays.label')}
        className="flex flex-wrap items-center justify-center gap-2"
      >
        {onUseCode ? (
          <button type="button" className={METHOD} onClick={onUseCode}>
            <KeyGlassIcon aria-hidden="true" className="size-4" />
            {t('otherWays.code')}
          </button>
        ) : null}
        <button type="button" className={METHOD} onClick={onUseTerminal}>
          <TerminalGlassIcon aria-hidden="true" className="size-4" />
          {t('otherWays.terminal')}
        </button>
        <div className="flex w-full justify-center">
          <LockedOutDialog username={username} />
        </div>
      </div>
    </div>
  )
}

// ref: ccf6504ba263
