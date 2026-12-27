import { ArrowLeftGlassIcon, ChevronDownGlassIcon } from '@thesvg/ui-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useBrand } from '../hooks/useBrand'
import { cliCommand } from '../lib/cliCommand'
import { useServerBase } from '../lib/serverAddress'
import { ServerAddressNote } from './ServerAddressNote'
import { Button } from './ui/button'
import { CopyButton } from './ui/copy-button'
import { Display } from './ui/typography'

// One line that scrolls, so an address is never broken across lines.
function Command({ value }: { value: string }) {
  const { t } = useTranslation('common')
  return (
    <div className="flex items-center gap-2 rounded-lg border border-glinr-code-border bg-glinr-code-bg py-1.5 ps-3 pe-1.5">
      <code
        tabIndex={0}
        role="group"
        aria-label={t('codeBlock.commandRegion')}
        dir="ltr"
        className="min-w-0 flex-1 overflow-x-auto rounded-sm py-1 font-mono text-xs whitespace-pre text-glinr-code-fg focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      >
        {value}
      </code>
      <CopyButton value={value} variant="ghost" />
    </div>
  )
}

function Step({ number, children }: { number: number; children: ReactNode }) {
  return (
    <li className="flex gap-3">
      <span
        aria-hidden="true"
        className="grid size-6 shrink-0 place-items-center rounded-full border border-border bg-card text-xs text-muted-foreground tabular-nums"
      >
        {number}
      </span>
      <div className="min-w-0 flex-1 space-y-2 text-sm text-muted-foreground">
        {children}
      </div>
    </li>
  )
}

/** TerminalSignIn is the card screen for signing in from a CLI. */
export function TerminalSignIn({ onBack }: { onBack: () => void }) {
  const { t } = useTranslation('signIn')
  const brand = useBrand()
  const server = `--api-url ${useServerBase().base}`
  return (
    <div data-step="3" className="space-y-4">
      <Display as="h1" size="greeting">
        {t('otherWays.terminal')}
      </Display>
      <ol className="space-y-4">
        <Step number={1}>
          <p>{t('otherWays.terminalNeeds')}</p>
          <Command value={cliCommand(brand, `auth open ${server}`)} />
        </Step>
        <Step number={2}>
          <p>{t('otherWays.terminalOpens')}</p>
        </Step>
      </ol>
      <details className="group">
        <summary className="flex min-h-9 cursor-pointer list-none items-center gap-2 rounded-md text-sm text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
          <ChevronDownGlassIcon
            aria-hidden="true"
            className="size-4 group-open:rotate-180 motion-safe:transition-transform"
          />
          {t('otherWays.terminalFallback')}
        </summary>
        <div className="pt-2">
          <Command value={cliCommand(brand, `login ${server}`)} />
        </div>
      </details>
      <ServerAddressNote />
      <Button
        type="button"
        variant="link"
        className="min-h-8 w-full gap-2 text-xs text-muted-foreground"
        onClick={onBack}
      >
        <ArrowLeftGlassIcon
          aria-hidden="true"
          className="size-4 rtl:rotate-180"
        />
        {t('twoFactor.back')}
      </Button>
    </div>
  )
}

// ref: 129f16a248dc
