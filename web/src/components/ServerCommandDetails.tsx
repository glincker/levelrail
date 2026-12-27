import { ChevronDownGlassIcon, TerminalGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { CopyLine } from './LockedOutDialog'

export function ServerCommandDetails({
  command,
  hint,
  children,
}: {
  command: string
  hint?: string
  children: React.ReactNode
}) {
  const { t } = useTranslation('signIn')
  return (
    <details className="group rounded-xl border border-border bg-card shadow-(--glinr-elev-1) open:bg-muted/20 open:shadow-(--glinr-elev-card)">
      <summary className="flex min-h-12 cursor-pointer list-none items-center gap-3 rounded-xl px-4 text-sm font-medium hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
        <TerminalGlassIcon
          className="size-5 text-muted-foreground"
          aria-hidden="true"
        />
        {t('approval.serverTitle')}
        <ChevronDownGlassIcon
          aria-hidden="true"
          className="ms-auto size-4 text-muted-foreground group-open:rotate-180 motion-safe:transition-transform"
        />
      </summary>
      <div className="space-y-3 px-4 pt-1 pb-4 [&_code]:whitespace-pre-wrap [&_code]:break-all">
        {hint ? <p className="text-sm text-muted-foreground">{hint}</p> : null}
        <CopyLine value={command} />
        {children}
      </div>
    </details>
  )
}

// ref: 8a5031b5f099
