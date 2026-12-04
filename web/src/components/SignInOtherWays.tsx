import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TerminalGlassIcon } from '@thesvg/ui-react'
import { useBrand } from '../hooks/useBrand'
import { cliCommand } from '../lib/cliCommand'
import { isDesktopShell, requestDesktopSignIn } from '../lib/sessionLinkHash'
import { loginOptionsQueryOptions } from '../queries/signIn'
import { CopyLine } from './LockedOutDialog'
import { Button } from './ui/button'

/** SignInOtherWays keeps the sign-in page from being a dead end for whoever holds a terminal, the desktop app or the host. */
export function SignInOtherWays() {
  const { t } = useTranslation('signIn')
  const brand = useBrand()
  const options = useQuery(loginOptionsQueryOptions())
  return (
    <section
      aria-labelledby="other-ways-title"
      className="space-y-2 rounded-lg border border-border/60 p-3"
    >
      <h2 id="other-ways-title" className="text-xs font-medium text-foreground">
        {t('otherWays.title')}
      </h2>
      {options.data?.code_login && options.data.email_configured === false ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('otherWays.noEmail')}
        </p>
      ) : null}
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
      <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <TerminalGlassIcon className="size-5" aria-hidden="true" />
        {t('otherWays.terminal')}
      </p>
      <CopyLine value={cliCommand(brand, 'auth open')} />
      <p className="text-xs text-muted-foreground">{t('otherWays.host')}</p>
    </section>
  )
}

// ref: ccf6504ba263
