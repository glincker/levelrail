import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBrand } from '../hooks/useBrand'
import { cliCommand } from '../lib/cliCommand'
import { isDesktopShell, requestDesktopSignIn } from '../lib/sessionLinkHash'
import { CopyLine, LockedOutDialog } from './LockedOutDialog'
import { Button } from './ui/button'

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
  const server = `--api-url ${window.location.origin}`
  return (
    <div className="space-y-2">
      {isDesktopShell() ? (
        <Button
          type="button"
          variant="outline"
          className="w-full"
          onClick={requestDesktopSignIn}
        >
          {t('otherWays.desktop')}
        </Button>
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
                <CopyLine value={cliCommand(brand, `auth open ${server}`)} />
              </li>
              <li>{t('otherWays.terminalOpens')}</li>
            </ol>
            <p className="text-xs text-muted-foreground">
              {t('otherWays.terminalFallback')}
            </p>
            <CopyLine value={cliCommand(brand, `login ${server}`)} />
          </div>
        ) : null}
      </div>
    </div>
  )
}

// ref: ccf6504ba263
