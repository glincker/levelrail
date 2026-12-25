import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBrand } from '../hooks/useBrand'
import { cliCommand } from '../lib/cliCommand'
import { isDesktopShell, requestDesktopSignIn } from '../lib/sessionLinkHash'
import { DESKTOP_ANSWER_WAIT_MS } from '../lib/signInTimings'
import { LockedOutDialog } from './LockedOutDialog'
import { ServerAddressNote } from './ServerAddressNote'
import { Button } from './ui/button'
import { CommandBlock } from './ui/code-block'
import { useServerBase } from '../lib/serverAddress'

const QUIET =
  'inline-flex min-h-8 items-center text-xs text-muted-foreground underline underline-offset-4 hover:text-foreground'

/** SignInOtherWays is one quiet row; commands appear only when someone asks for them. */
export function SignInOtherWays({
  onUseCode,
  username,
}: {
  onUseCode?: () => void
  // What this browser typed or remembered, never anything from the URL.
  username?: string
}) {
  const { t } = useTranslation('signIn')
  const brand = useBrand()
  const panelId = useId()
  const [terminalOpen, setTerminalOpen] = useState(false)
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
  const { base } = useServerBase()
  const server = `--api-url ${base}`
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
        className="flex flex-wrap items-center justify-center gap-x-2"
      >
        {onUseCode ? (
          <>
            <button type="button" className={QUIET} onClick={onUseCode}>
              {t('otherWays.code')}
            </button>
            <span aria-hidden="true" className="text-muted-foreground">
              ·
            </span>
          </>
        ) : null}
        <button
          type="button"
          className={QUIET}
          aria-expanded={terminalOpen}
          aria-controls={panelId}
          onClick={() => {
            setTerminalOpen((open) => !open)
          }}
        >
          {t('otherWays.terminal')}
        </button>
        <span aria-hidden="true" className="text-muted-foreground">
          ·
        </span>
        <LockedOutDialog username={username} />
      </div>
      <div id={panelId} hidden={!terminalOpen}>
        {terminalOpen ? (
          <div className="space-y-2 rounded-lg border border-border/60 p-3">
            <p className="text-xs text-foreground">
              {t('otherWays.terminalNeeds')}
            </p>
            <ol className="list-decimal space-y-2 pl-4 text-xs text-muted-foreground">
              <li>
                <CommandBlock
                  code={cliCommand(brand, `auth open ${server}`)}
                  wrap
                />
              </li>
              <li>{t('otherWays.terminalOpens')}</li>
            </ol>
            <p className="text-xs text-muted-foreground">
              {t('otherWays.terminalFallback')}
            </p>
            <CommandBlock code={cliCommand(brand, `login ${server}`)} wrap />
            <ServerAddressNote />
          </div>
        ) : null}
      </div>
    </div>
  )
}

// ref: ccf6504ba263
